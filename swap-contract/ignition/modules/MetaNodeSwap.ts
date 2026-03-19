import { buildModule } from "@nomicfoundation/hardhat-ignition/modules";

/**
 * MetaNodeSwap 部署模块
 *
 * 合约验证：部署时使用 --verify 参数可自动在 Etherscan 上验证源码，例如：
 *   npx hardhat run scripts/deploy-metanodeswap.ts --network sepolia
 * 或直接：
 *   npx hardhat ignition deploy ignition/modules/MetaNodeSwap.ts --network sepolia --verify
 *
 * 需设置 ETHERSCAN_API_KEY 环境变量。
 */
const MetaNodeSwapModule = buildModule("MetaNodeSwap", (m) => {
  const poolManager = m.contract("PoolManager");
  const swapRouter = m.contract("SwapRouter", [poolManager]);
  const positionManager = m.contract("PositionManager", [poolManager]);

  return {
    poolManager,
    swapRouter,
    positionManager,
  };
});

export default MetaNodeSwapModule;
