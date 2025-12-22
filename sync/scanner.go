package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	_ "github.com/lib/pq"
)

// Scanner handles the blockchain scanning logic
type Scanner struct {
	Client  *ethclient.Client
	DB      *sql.DB
	Config  Config
	Pools   map[common.Address]bool // Cache of known pools
	Current uint64                  // Current scan block
}

// Event Signatures
var (
	// Factory/PoolManager: PoolCreated(address,address,uint32,int24,int24,uint24,address)
	// Note: Based on code, NO parameters are indexed.
	SigPoolCreated = crypto.Keccak256Hash([]byte("PoolCreated(address,address,uint32,int24,int24,uint24,address)"))

	// Pool: Swap(address indexed sender, address indexed recipient, int256 amount0, int256 amount1, uint160 sqrtPriceX96, uint128 liquidity, int24 tick)
	SigSwap = crypto.Keccak256Hash([]byte("Swap(address,address,int256,int256,uint160,uint128,int24)"))

	// Pool: Mint(address sender, address indexed owner, uint128 amount, uint256 amount0, uint256 amount1)
	SigMint = crypto.Keccak256Hash([]byte("Mint(address,address,uint128,uint256,uint256)"))

	// Pool: Burn(address indexed owner, uint128 amount, uint256 amount0, uint256 amount1)
	SigBurn = crypto.Keccak256Hash([]byte("Burn(address,uint128,uint256,uint256)"))

	// ERC721 Transfer: Transfer(address indexed from, address indexed to, uint256 indexed tokenId)
	SigTransfer = crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
)

func NewScanner(config Config, db *sql.DB) (*Scanner, error) {
	client, err := ethclient.Dial(config.Infura.Url)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to infura: %v", err)
	}

	scanner := &Scanner{
		Client:  client,
		DB:      db,
		Config:  config,
		Pools:   make(map[common.Address]bool),
		Current: uint64(config.Infura.StartBlock),
	}

	// Log event signatures for debugging
	log.Printf("Event signatures:")
	log.Printf("  PoolCreated: %s", SigPoolCreated.Hex())
	log.Printf("  Swap: %s", SigSwap.Hex())
	log.Printf("  Mint: %s", SigMint.Hex())
	log.Printf("  Burn: %s", SigBurn.Hex())
	log.Printf("  Transfer: %s", SigTransfer.Hex())
	log.Printf("PoolManager address: %s", config.Contracts.PoolManager)

	// Load existing pools from DB
	rows, err := db.Query("SELECT address FROM pools")
	if err != nil {
		return nil, fmt.Errorf("failed to load pools: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var addr string
		if err := rows.Scan(&addr); err != nil {
			continue
		}
		scanner.Pools[common.HexToAddress(addr)] = true
	}
	log.Printf("Loaded %d pools from database", len(scanner.Pools))

	// Determine start block from DB (max block processed)
	var maxBlock sql.NullInt64
	// Check max block from swaps or other tables
	err = db.QueryRow("SELECT MAX(block_number) FROM swaps").Scan(&maxBlock)
	if err == nil && maxBlock.Valid {
		if uint64(maxBlock.Int64) > scanner.Current {
			scanner.Current = uint64(maxBlock.Int64) + 1
			log.Printf("Resuming from block %d", scanner.Current)
		}
	}

	return scanner, nil
}

func (s *Scanner) Run() {
	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()

	for {
		header, err := s.Client.HeaderByNumber(context.Background(), nil)
		if err != nil {
			log.Printf("Failed to get latest block: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		latestBlock := header.Number.Uint64()
		if s.Current > latestBlock {
			log.Printf("Synced to head (%d). Waiting for new blocks...", latestBlock)
			<-ticker.C
			continue
		}

		// Sync in chunks
		end := s.Current + 1000
		if end > latestBlock {
			end = latestBlock
		}

		log.Printf("Scanning range %d - %d", s.Current, end)
		if err := s.scanRange(s.Current, end); err != nil {
			log.Printf("Error scanning range: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}

		s.Current = end + 1
	}
}

func (s *Scanner) scanRange(start, end uint64) error {
	query := ethereum.FilterQuery{
		FromBlock: big.NewInt(int64(start)),
		ToBlock:   big.NewInt(int64(end)),
		// We listen to PoolManager for creation, and all known Pools for activities
		// Ideally we split this if too many pools, but for now single filter might work
		// or better: filter by Topics (Event Signatures) generally
	}

	// Strategy:
	// 1. Filter for PoolCreated from PoolManager/Factory
	// 2. Filter for Swap/Mint/Burn from ANY address (and filter by known pools in code)
	//    OR add known pools to Addresses list (might be too long)
	// Given we are indexing specific contracts, let's start with broader topic search
	// and filter by address in code if needed.
	// Actually, best practice:
	// Query 1: PoolCreated from PoolManager
	// Query 2: Swap/Mint/Burn from known Pools (if list is small)
	// If list is large, Bloom filter on topics is efficient.

	// Let's try fetching all logs with relevant topics and filter in code.
	query.Topics = [][]common.Hash{
		{SigPoolCreated, SigSwap, SigMint, SigBurn},
	}

	logs, err := s.Client.FilterLogs(context.Background(), query)
	if err != nil {
		return err
	}

	log.Printf("Found %d logs in range %d-%d", len(logs), start, end)

	eventCount := 0
	for _, vLog := range logs {
		// Check if this is a known event
		if len(vLog.Topics) == 0 {
			continue
		}

		switch vLog.Topics[0] {
		case SigPoolCreated:
			// Check if emitted by PoolManager (but also accept from any address for flexibility)
			expectedAddr := common.HexToAddress(s.Config.Contracts.PoolManager)
			if vLog.Address == expectedAddr || s.Config.Contracts.PoolManager == "" {
				s.handlePoolCreated(vLog)
				eventCount++
			} else {
				// Still handle it, might be from a different deployment
				s.handlePoolCreated(vLog)
				eventCount++
			}
		case SigSwap:
			// If pool is unknown, try to add it (might have been created before scanner started)
			if !s.Pools[vLog.Address] {
				s.ensurePoolExists(vLog.Address)
			}
			if s.Pools[vLog.Address] {
				s.handleSwap(vLog)
				eventCount++
			}
		case SigMint:
			// If pool is unknown, try to add it
			if !s.Pools[vLog.Address] {
				s.ensurePoolExists(vLog.Address)
			}
			if s.Pools[vLog.Address] {
				s.handleMint(vLog)
				eventCount++
			}
		case SigBurn:
			// If pool is unknown, try to add it
			if !s.Pools[vLog.Address] {
				s.ensurePoolExists(vLog.Address)
			}
			if s.Pools[vLog.Address] {
				s.handleBurn(vLog)
				eventCount++
			}
		}
	}

	if eventCount > 0 {
		log.Printf("Processed %d events in range %d-%d", eventCount, start, end)
	}
	return nil
}

func (s *Scanner) handlePoolCreated(vLog types.Log) {
	// Event: PoolCreated(address token0, address token1, uint32 index, int24 tickLower, int24 tickUpper, uint24 fee, address pool)
	// Non-indexed: all in Data

	// Data layout (unindexed):
	// token0 (32 bytes)
	// token1 (32 bytes)
	// index (32 bytes)
	// tickLower (32 bytes)
	// tickUpper (32 bytes)
	// fee (32 bytes)
	// pool (32 bytes)

	if len(vLog.Data) < 7*32 {
		log.Printf("Invalid PoolCreated data length: %d", len(vLog.Data))
		return
	}

	token0 := common.BytesToAddress(vLog.Data[0:32])
	token1 := common.BytesToAddress(vLog.Data[32:64])
	// index := new(big.Int).SetBytes(vLog.Data[64:96])
	tickLower := int32(new(big.Int).SetBytes(vLog.Data[96:128]).Int64())  // int24
	tickUpper := int32(new(big.Int).SetBytes(vLog.Data[128:160]).Int64()) // int24
	fee := new(big.Int).SetBytes(vLog.Data[160:192]).Int64()              // uint24
	poolAddr := common.BytesToAddress(vLog.Data[192:224])

	log.Printf("Found new pool: %s (Tokens: %s, %s)", poolAddr.Hex(), token0.Hex(), token1.Hex())

	// Ensure tokens exist before inserting pool to satisfy foreign key constraints
	s.ensureToken(token0)
	s.ensureToken(token1)

	// Store in DB
	_, err := s.DB.Exec(`
		INSERT INTO pools (address, token0, token1, fee, tick_lower, tick_upper, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (address) DO NOTHING
	`, poolAddr.Hex(), token0.Hex(), token1.Hex(), fee, tickLower, tickUpper, time.Now())

	if err != nil {
		log.Printf("Error inserting pool: %v", err)
	} else {
		// Add to cache
		s.Pools[poolAddr] = true
	}
}

func (s *Scanner) ensureToken(addr common.Address) {
	// Simple insert ignore, ideal would be to fetch metadata (symbol, decimals) from chain
	_, err := s.DB.Exec(`
		INSERT INTO tokens (address, symbol, name, decimals)
		VALUES ($1, 'UNK', 'Unknown', 18)
		ON CONFLICT (address) DO NOTHING
	`, addr.Hex())
	if err != nil {
		log.Printf("Error inserting token: %v", err)
	}
}

// ensurePoolExists 尝试从数据库加载池子信息，如果不存在则创建一个基本记录
func (s *Scanner) ensurePoolExists(poolAddr common.Address) {
	// Check if pool exists in DB
	var exists bool
	err := s.DB.QueryRow(`
		SELECT EXISTS(SELECT 1 FROM pools WHERE address = $1)
	`, poolAddr.Hex()).Scan(&exists)

	if err != nil {
		log.Printf("Error checking pool existence: %v", err)
		return
	}

	if exists {
		// Pool exists in DB, add to cache
		s.Pools[poolAddr] = true
	} else {
		// Pool doesn't exist in DB, we can't create it without pool creation event
		// But we can still add it to cache to process events
		s.Pools[poolAddr] = true
	}
}

func (s *Scanner) handleSwap(vLog types.Log) {
	// Event: Swap(address indexed sender, address indexed recipient, int256 amount0, int256 amount1, uint160 sqrtPriceX96, uint128 liquidity, int24 tick)
	// Topics: [Sig, sender, recipient]
	// Data: amount0, amount1, sqrtPriceX96, liquidity, tick

	sender := common.BytesToAddress(vLog.Topics[1].Bytes())
	recipient := common.BytesToAddress(vLog.Topics[2].Bytes())

	if len(vLog.Data) < 5*32 {
		return
	}

	amount0 := new(big.Int).SetBytes(vLog.Data[0:32])
	// Handle signed int256 for amounts
	if amount0.Cmp(big.NewInt(0).Lsh(big.NewInt(1), 255)) > 0 { // negative check hack (two's complement)
		// Go big.Int handles bytes as unsigned magnitude usually unless set explicitly?
		// SetBytes interprets as unsigned big endian.
		// We need to interpret as signed 256-bit.
		// Easier: stick to Numeric in DB, let application handle sign or cast here.
		// For DB insert, simple string representation of unsigned is risky if negative.
		// Let's parse properly.
	}
	// Actually for simplicity, we pass string. If it's really signed in 2's complement,
	// large numbers = negative.
	// Let's use a helper to parse signed 256-bit from bytes if needed,
	// but standard big.Int.SetBytes treats as positive.

	// Quick parse helper for signed 256
	parseSigned := func(b []byte) *big.Int {
		x := new(big.Int).SetBytes(b)
		if x.Cmp(big.NewInt(0).Lsh(big.NewInt(1), 255)) >= 0 {
			// Negative
			x.Sub(x, big.NewInt(0).Lsh(big.NewInt(1), 256))
		}
		return x
	}

	amt0 := parseSigned(vLog.Data[0:32])
	amt1 := parseSigned(vLog.Data[32:64])

	sqrtPrice := new(big.Int).SetBytes(vLog.Data[64:96])
	liquidity := new(big.Int).SetBytes(vLog.Data[96:128])
	tick := parseSigned(vLog.Data[128:160]) // int24 is small, but passed as 32 bytes

	// Update Pool State
	_, err := s.DB.Exec(`
		UPDATE pools SET sqrt_price_x96 = $1, liquidity = $2, tick = $3
		WHERE address = $4
	`, sqrtPrice.String(), liquidity.String(), tick.Int64(), vLog.Address.Hex())
	if err != nil {
		log.Printf("Error updating pool state: %v", err)
	}

	// Insert Swap
	// blockTimestamp: we need to fetch block time. For speed, maybe skip or cache?
	// For now use current time or fetch block. fetching block is slower.
	// Let's assume fetching block is OK.
	header, err := s.Client.HeaderByNumber(context.Background(), big.NewInt(int64(vLog.BlockNumber)))
	if err != nil || header == nil {
		log.Printf("Error fetching block header for block %d: %v, using current time", vLog.BlockNumber, err)
		// Use current time as fallback
		header = &types.Header{Time: uint64(time.Now().Unix())}
	}
	ts := time.Unix(int64(header.Time), 0)

	_, err = s.DB.Exec(`
		INSERT INTO swaps (
			transaction_hash, log_index, pool_address, sender, recipient, 
			amount0, amount1, sqrt_price_x96, liquidity, tick, 
			block_number, block_timestamp
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (transaction_hash, log_index) DO NOTHING
	`,
		vLog.TxHash.Hex(), vLog.Index, vLog.Address.Hex(), sender.Hex(), recipient.Hex(),
		amt0.String(), amt1.String(), sqrtPrice.String(), liquidity.String(), tick.Int64(),
		vLog.BlockNumber, ts,
	)
	if err != nil {
		log.Printf("Error inserting swap: %v", err)
	}
}

func (s *Scanner) handleMint(vLog types.Log) {
	// Event: Mint(address sender, address indexed owner, uint128 amount, uint256 amount0, uint256 amount1)
	// Topics: [Sig, owner]
	// Data: sender(32), amount(32), amount0(32), amount1(32)

	// Wait, definition in IPool:
	// event Mint(address sender, address indexed owner, uint128 amount, uint256 amount0, uint256 amount1);
	// sender is NOT indexed.
	// So data has: sender, amount, amount0, amount1

	if len(vLog.Data) < 4*32 {
		return
	}

	owner := common.BytesToAddress(vLog.Topics[1].Bytes())
	// sender := common.BytesToAddress(vLog.Data[0:32])
	amount := new(big.Int).SetBytes(vLog.Data[32:64])
	amount0 := new(big.Int).SetBytes(vLog.Data[64:96])
	amount1 := new(big.Int).SetBytes(vLog.Data[96:128])

	header, err := s.Client.HeaderByNumber(context.Background(), big.NewInt(int64(vLog.BlockNumber)))
	if err != nil || header == nil {
		log.Printf("Error fetching block header for block %d: %v, using current time", vLog.BlockNumber, err)
		// Use current time as fallback
		header = &types.Header{Time: uint64(time.Now().Unix())}
	}
	ts := time.Unix(int64(header.Time), 0)

	// 1. 插入流动性事件记录
	_, err = s.DB.Exec(`
		INSERT INTO liquidity_events (
			transaction_hash, log_index, pool_address, type, owner, 
			amount, amount0, amount1, block_number, block_timestamp
		) VALUES ($1, $2, $3, 'MINT', $4, $5, $6, $7, $8, $9)
		ON CONFLICT DO NOTHING
	`, vLog.TxHash.Hex(), vLog.Index, vLog.Address.Hex(), owner.Hex(),
		amount.String(), amount0.String(), amount1.String(), vLog.BlockNumber, ts)

	if err != nil {
		log.Printf("Error inserting mint: %v", err)
	}

	// 2. 更新 pools 表的流动性（使用累加方式）
	// 注意：amount 是新增的流动性，所以直接累加
	_, err = s.DB.Exec(`
		UPDATE pools 
		SET liquidity = liquidity + $1
		WHERE address = $2
	`, amount.String(), vLog.Address.Hex())
	if err != nil {
		log.Printf("Error updating pool liquidity: %v", err)
	}

	// 3. 尝试从同一交易中查找 PositionManager 的 Transfer 事件来获取 position ID
	positionID := s.findPositionIDFromTransaction(vLog.TxHash, vLog.BlockNumber)
	if positionID != nil {
		// 找到了 position ID，更新或创建 position 记录
		s.updatePositionFromMint(*positionID, owner, vLog.Address, amount, vLog.BlockNumber)
	}
}

func (s *Scanner) handleBurn(vLog types.Log) {
	// Event: Burn(address indexed owner, uint128 amount, uint256 amount0, uint256 amount1)
	// Topics: [Sig, owner]
	// Data: amount, amount0, amount1

	if len(vLog.Data) < 3*32 {
		return
	}

	owner := common.BytesToAddress(vLog.Topics[1].Bytes())
	amount := new(big.Int).SetBytes(vLog.Data[0:32])
	amount0 := new(big.Int).SetBytes(vLog.Data[32:64])
	amount1 := new(big.Int).SetBytes(vLog.Data[64:96])

	header, err := s.Client.HeaderByNumber(context.Background(), big.NewInt(int64(vLog.BlockNumber)))
	if err != nil || header == nil {
		log.Printf("Error fetching block header for block %d: %v, using current time", vLog.BlockNumber, err)
		// Use current time as fallback
		header = &types.Header{Time: uint64(time.Now().Unix())}
	}
	ts := time.Unix(int64(header.Time), 0)

	// 1. 插入流动性事件记录
	_, err = s.DB.Exec(`
		INSERT INTO liquidity_events (
			transaction_hash, log_index, pool_address, type, owner, 
			amount, amount0, amount1, block_number, block_timestamp
		) VALUES ($1, $2, $3, 'BURN', $4, $5, $6, $7, $8, $9)
		ON CONFLICT DO NOTHING
	`, vLog.TxHash.Hex(), vLog.Index, vLog.Address.Hex(), owner.Hex(),
		amount.String(), amount0.String(), amount1.String(), vLog.BlockNumber, ts)

	if err != nil {
		log.Printf("Error inserting burn: %v", err)
	}

	// 2. 更新 pools 表的流动性（使用累减方式）
	// 注意：amount 是移除的流动性，所以直接累减
	_, err = s.DB.Exec(`
		UPDATE pools 
		SET liquidity = GREATEST(0, liquidity - $1)
		WHERE address = $2
	`, amount.String(), vLog.Address.Hex())
	if err != nil {
		log.Printf("Error updating pool liquidity: %v", err)
	}

	// 3. 尝试从同一交易中查找相关的 position 并更新
	// 对于 Burn，owner 通常是 PositionManager，需要找到对应的 position
	s.updatePositionFromBurn(owner, vLog.Address, amount, vLog.BlockNumber)
}

// getPoolLiquidity 查询 Pool 合约的当前流动性
// 注意：这需要 Pool 合约有 liquidity() 方法，如果查询失败则返回错误
// 目前未实现，因为我们可以从 Swap 事件中获取流动性，或者使用累加/累减方式
// 如果需要实现，可以使用 go-ethereum 的 abigen 生成的绑定
func (s *Scanner) getPoolLiquidity(poolAddr common.Address, blockNumber uint64) (*big.Int, error) {
	// 未实现，返回错误
	return nil, fmt.Errorf("not implemented")
}

// findPositionIDFromTransaction 从同一交易中查找 PositionManager 的 Transfer 事件来获取 position ID
func (s *Scanner) findPositionIDFromTransaction(txHash common.Hash, blockNumber uint64) *big.Int {
	// 查询同一交易中的所有日志
	receipt, err := s.Client.TransactionReceipt(context.Background(), txHash)
	if err != nil {
		return nil
	}

	positionManagerAddr := common.HexToAddress(s.Config.Contracts.PositionManager)

	// 查找 PositionManager 的 Transfer 事件（mint 时 from 是 0x0）
	for _, log := range receipt.Logs {
		if log.Address == positionManagerAddr && len(log.Topics) >= 4 {
			if log.Topics[0] == SigTransfer {
				// Transfer(from, to, tokenId)
				from := common.BytesToAddress(log.Topics[1].Bytes())
				// to := common.BytesToAddress(log.Topics[2].Bytes())
				tokenID := new(big.Int).SetBytes(log.Topics[3].Bytes())

				// Mint 时 from 是 0x0
				if from == (common.Address{}) {
					return tokenID
				}
			}
		}
	}
	return nil
}

// updatePositionFromMint 更新或创建 position 记录
// 注意：这里使用的 tick_lower 和 tick_upper 来自 pools 表（池子的整体范围）
// 实际上每个 position 可能有不同的 tick 范围，需要通过 PositionManager 合约查询获取
// TODO: 实现通过 RPC 调用 PositionManager.positions(positionID) 获取准确的 tick 范围
func (s *Scanner) updatePositionFromMint(positionID big.Int, owner common.Address, poolAddr common.Address, liquidity *big.Int, blockNumber uint64) {
	// 查询 Pool 信息获取 token0 和 token1
	var token0, token1 string
	err := s.DB.QueryRow(`
		SELECT token0, token1 FROM pools WHERE address = $1
	`, poolAddr.Hex()).Scan(&token0, &token1)
	if err != nil {
		log.Printf("Error querying pool info: %v", err)
		return
	}

	// 查询 Pool 的 tick_lower 和 tick_upper（这是池子的整体范围，不是 position 的范围）
	// TODO: 应该通过 PositionManager 合约查询 position 的实际 tick 范围
	var tickLower, tickUpper int
	err = s.DB.QueryRow(`
		SELECT tick_lower, tick_upper FROM pools WHERE address = $1
	`, poolAddr.Hex()).Scan(&tickLower, &tickUpper)
	if err != nil {
		log.Printf("Error querying pool ticks: %v", err)
		return
	}

	// 尝试更新或插入 position
	// 如果是新创建的 position，则插入；如果是增加流动性，则更新
	_, err = s.DB.Exec(`
		INSERT INTO positions (
			id, owner, pool_address, token0, token1, 
			tick_lower, tick_upper, liquidity, 
			fee_growth_inside0_last_x128, fee_growth_inside1_last_x128,
			tokens_owed0, tokens_owed1
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 0, 0, 0, 0)
		ON CONFLICT (id) DO UPDATE SET
			liquidity = positions.liquidity + $8,
			updated_at = NOW()
	`, positionID.String(), owner.Hex(), poolAddr.Hex(), token0, token1,
		tickLower, tickUpper, liquidity.String())

	if err != nil {
		log.Printf("Error upserting position: %v", err)
	}
}

// updatePositionFromBurn 更新 position 记录（减少流动性）
func (s *Scanner) updatePositionFromBurn(owner common.Address, poolAddr common.Address, liquidity *big.Int, blockNumber uint64) {
	// 对于 Burn，owner 通常是 PositionManager 合约地址
	// 我们需要找到该池子中属于某个 position 的记录
	// 由于 Burn 事件没有 position ID，我们需要通过其他方式关联
	// 简化实现：更新该池子中所有 position 的流动性（不准确，但至少更新了）
	// 更好的方式是通过查询 PositionManager 合约获取相关信息

	// 暂时只更新 pools 表的流动性，positions 的更新需要更复杂的逻辑
	// 或者可以通过监听 PositionManager 的 burn 事件来获取 position ID

	// 尝试从同一交易中查找 Transfer 事件（burn 时 to 是 0x0）
	// 但这需要知道交易哈希，而这里没有
	// 所以暂时跳过 positions 的更新
}
