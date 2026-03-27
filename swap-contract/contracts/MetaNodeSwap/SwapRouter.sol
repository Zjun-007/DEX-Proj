// SPDX-License-Identifier: GPL-2.0-or-later
pragma solidity ^0.8.24;
pragma abicoder v2;

import "@openzeppelin/contracts/token/ERC20/IERC20.sol";
import "@openzeppelin/contracts/token/ERC20/extensions/IERC20Permit.sol";

import "./interfaces/ISwapRouter.sol";
import "./interfaces/IPool.sol";
import "./interfaces/IPoolManager.sol";
import "./interfaces/IWETH9.sol";
import "./libraries/TransferHelper.sol";
import "./base/Multicall.sol";

/// @title SwapRouter
/// @notice 兑换路由合约：面向用户提供「精确输入」「精确输出」兑换接口，支持按 indexPath 在多个池子中顺序成交；并实现 Pool 的 swap 回调，从用户转入输入代币。
/// @dev 报价接口 quoteExactInput/quoteExactOutput 通过故意 revert 携带 (amount0, amount1) 供链下解析，调用前需理解其 revert 语义。
contract SwapRouter is ISwapRouter, Multicall {
    /// @notice 池子管理器，用于根据 (tokenIn, tokenOut, index) 解析池子并执行 swap。
    IPoolManager public poolManager;
    /// @notice WETH9 合约地址，用于 ETH/WETH 包装与解包。
    address public immutable WETH9;

    constructor(address _poolManager, address _weth9) {
        poolManager = IPoolManager(_poolManager);
        WETH9 = _weth9;
    }

    receive() external payable {
        require(msg.sender == WETH9, "Not WETH9");
    }

    function multicall(
        bytes[] calldata data
    )
        public
        payable
        override(ISwapRouter, Multicall)
        returns (bytes[] memory results)
    {
        return super.multicall(data);
    }

    function wrapETH() external payable override {
        require(msg.value > 0, "No ETH");
        IWETH9(WETH9).deposit{value: msg.value}();
    }

    function unwrapWETH9(
        uint256 amountMinimum,
        address recipient
    ) external payable override {
        require(recipient != address(0), "Invalid recipient");
        uint256 balanceWETH = IERC20(WETH9).balanceOf(address(this));
        require(balanceWETH >= amountMinimum, "Insufficient WETH9");
        if (balanceWETH > 0) {
            IWETH9(WETH9).withdraw(balanceWETH);
            TransferHelper.safeTransferETH(recipient, balanceWETH);
        }
    }

    function refundETH() external payable override {
        if (address(this).balance > 0) {
            TransferHelper.safeTransferETH(msg.sender, address(this).balance);
        }
    }

    function sweepToken(
        address token,
        uint256 amountMinimum,
        address recipient
    ) external payable override {
        require(recipient != address(0), "Invalid recipient");
        uint256 balanceToken = IERC20(token).balanceOf(address(this));
        require(balanceToken >= amountMinimum, "Insufficient token");
        if (balanceToken > 0) {
            TransferHelper.safeTransfer(token, recipient, balanceToken);
        }
    }

    function selfPermit(
        address token,
        uint256 value,
        uint256 deadline,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) external payable override {
        IERC20Permit(token).permit(
            msg.sender,
            address(this),
            value,
            deadline,
            v,
            r,
            s
        );
    }

    function selfPermitIfNecessary(
        address token,
        uint256 value,
        uint256 deadline,
        uint8 v,
        bytes32 r,
        bytes32 s
    ) external payable override {
        if (IERC20(token).allowance(msg.sender, address(this)) < value) {
            IERC20Permit(token).permit(
                msg.sender,
                address(this),
                value,
                deadline,
                v,
                r,
                s
            );
        }
    }

    function _resolvePayer(
        address tokenIn,
        address recipient
    ) private view returns (address payer) {
        if (recipient == address(0)) {
            return address(0);
        }
        if (tokenIn == WETH9 && msg.value > 0) {
            // multicall 场景下，允许先 wrapETH 后直接由 Router 支付 WETH。
            return address(this);
        }
        return msg.sender;
    }

    /// @dev 解析报价 revert 中的 (amount0, amount1)，用于 quote 类接口的链下解析。
    function parseRevertReason(
        bytes memory reason
    ) private pure returns (int256, int256) {
        if (reason.length != 64) {
            if (reason.length < 68) revert("Unexpected error");
            assembly {
                reason := add(reason, 0x04)
            }
            revert(abi.decode(reason, (string)));
        }
        return abi.decode(reason, (int256, int256));
    }

    /// @notice 在单个池子内执行一次 swap，并捕获 revert 以解析报价结果（供 quote 使用）。
    function swapInPool(
        IPool pool,
        address recipient,
        bool zeroForOne,
        int256 amountSpecified,
        uint160 sqrtPriceLimitX96,
        bytes calldata data
    ) external returns (int256 amount0, int256 amount1) {
        try
            pool.swap(
                recipient,
                zeroForOne,
                amountSpecified,
                sqrtPriceLimitX96,
                data
            )
        returns (int256 _amount0, int256 _amount1) {
            return (_amount0, _amount1);
        } catch (bytes memory reason) {
            return parseRevertReason(reason);
        }
    }

    function _swapSingle(
        address tokenIn,
        address tokenOut,
        uint32 index,
        address recipient,
        bool zeroForOne,
        int256 amountSpecified,
        uint160 sqrtPriceLimitX96,
        address payer
    ) private returns (int256 amount0, int256 amount1) {
        address poolAddress = poolManager.getPool(tokenIn, tokenOut, index);
        require(poolAddress != address(0), "Pool not found");

        bytes memory data = abi.encode(tokenIn, tokenOut, index, payer);
        return
            this.swapInPool(
                IPool(poolAddress),
                recipient,
                zeroForOne,
                amountSpecified,
                sqrtPriceLimitX96,
                data
            );
    }

    /// @notice 精确输入兑换：指定输入代币数量与最少输出数量，按 indexPath 依次在多个池子中兑换，满足 amountOut >= amountOutMinimum 才成功；用户需对 SwapRouter 授权输入代币。
    /// @param params 包含 tokenIn、tokenOut、indexPath、recipient、amountIn、amountOutMinimum、sqrtPriceLimitX96 等
    /// @return amountOut 实际得到的输出代币数量
    function exactInput(
        ExactInputParams calldata params
    ) external payable override returns (uint256 amountOut) {
        // 记录确定的输入 token 的 amount
        uint256 amountIn = params.amountIn;

        // 根据 tokenIn 和 tokenOut 的大小关系，确定是从 token0 到 token1 还是从 token1 到 token0
        bool zeroForOne = params.tokenIn < params.tokenOut;
        address payer = _resolvePayer(params.tokenIn, params.recipient);

        // 遍历指定的每一个 pool
        for (uint256 i = 0; i < params.indexPath.length; i++) {
            (int256 amount0, int256 amount1) = _swapSingle(
                params.tokenIn,
                params.tokenOut,
                params.indexPath[i],
                params.recipient,
                zeroForOne,
                int256(amountIn),
                params.sqrtPriceLimitX96,
                payer
            );

            // 更新 amountIn 和 amountOut
            amountIn -= uint256(zeroForOne ? amount0 : amount1);
            amountOut += uint256(zeroForOne ? -amount1 : -amount0);

            // 如果 amountIn 为 0，表示交换完成，跳出循环
            if (amountIn == 0) {
                break;
            }
        }

        // 如果交换到的 amountOut 小于指定的最少数量 amountOutMinimum，则抛出错误
        require(amountOut >= params.amountOutMinimum, "Slippage exceeded");

        // 发送 Swap 事件
        emit Swap(msg.sender, zeroForOne, params.amountIn, amountIn, amountOut);

        // 返回 amountOut
        return amountOut;
    }

    /// @notice 精确输出兑换：指定输出代币数量与最大输入数量，按 indexPath 依次在多个池子中兑换，满足 amountIn <= amountInMaximum 才成功；用户需对 SwapRouter 授权足够输入代币。
    /// @param params 包含 tokenIn、tokenOut、indexPath、recipient、amountOut、amountInMaximum、sqrtPriceLimitX96 等
    /// @return amountIn 实际消耗的输入代币数量
    function exactOutput(
        ExactOutputParams calldata params
    ) external payable override returns (uint256 amountIn) {
        // 记录确定的输出 token 的 amount
        uint256 amountOut = params.amountOut;

        // 根据 tokenIn 和 tokenOut 的大小关系，确定是从 token0 到 token1 还是从 token1 到 token0
        bool zeroForOne = params.tokenIn < params.tokenOut;
        address payer = _resolvePayer(params.tokenIn, params.recipient);

        // 遍历指定的每一个 pool
        for (uint256 i = 0; i < params.indexPath.length; i++) {
            (int256 amount0, int256 amount1) = _swapSingle(
                params.tokenIn,
                params.tokenOut,
                params.indexPath[i],
                params.recipient,
                zeroForOne,
                -int256(amountOut),
                params.sqrtPriceLimitX96,
                payer
            );

            // 更新 amountOut 和 amountIn
            amountOut -= uint256(zeroForOne ? -amount1 : -amount0);
            amountIn += uint256(zeroForOne ? amount0 : amount1);

            // 如果 amountOut 为 0，表示交换完成，跳出循环
            if (amountOut == 0) {
                break;
            }
        }

        // 如果交换到指定数量 tokenOut 消耗的 tokenIn 数量超过指定的最大值，报错
        require(amountIn <= params.amountInMaximum, "Slippage exceeded");

        // 发射 Swap 事件
        emit Swap(
            msg.sender,
            zeroForOne,
            params.amountOut,
            amountOut,
            amountIn
        );

        // 返回交换后的 amountIn
        return amountIn;
    }

    /// @notice 报价：指定输入数量，模拟 exactInput 得到输出数量；因 recipient=0 会触发 swapCallback 中 revert 携带 (amount0, amount1)，需在链下用 try/catch 或 staticcall 解析。
    function quoteExactInput(
        QuoteExactInputParams calldata params
    ) external override returns (uint256 amountOut) {
        // 因为没有实际 approve，所以这里交易会报错，我们捕获错误信息，解析需要多少 token

        return
            this.exactInput(
                ExactInputParams({
                    tokenIn: params.tokenIn,
                    tokenOut: params.tokenOut,
                    indexPath: params.indexPath,
                    recipient: address(0),
                    deadline: block.timestamp + 1 hours,
                    amountIn: params.amountIn,
                    amountOutMinimum: 0,
                    sqrtPriceLimitX96: params.sqrtPriceLimitX96
                })
            );
    }

    /// @notice 报价：指定输出数量，模拟 exactOutput 得到所需输入数量；同样通过 revert 返回结果，需链下解析。
    function quoteExactOutput(
        QuoteExactOutputParams calldata params
    ) external override returns (uint256 amountIn) {
        return
            this.exactOutput(
                ExactOutputParams({
                    tokenIn: params.tokenIn,
                    tokenOut: params.tokenOut,
                    indexPath: params.indexPath,
                    recipient: address(0),
                    deadline: block.timestamp + 1 hours,
                    amountOut: params.amountOut,
                    amountInMaximum: type(uint256).max,
                    sqrtPriceLimitX96: params.sqrtPriceLimitX96
                })
            );
    }

    /// @notice Pool.swap 的回调：从 data 解码 tokenIn、tokenOut、index、payer；若 payer 为 0 则视为报价请求，revert 携带 (amount0Delta, amount1Delta)；否则从 payer 向池子转入应付的输入代币。
    function swapCallback(
        int256 amount0Delta,
        int256 amount1Delta,
        bytes calldata data
    ) external override {
        // transfer token
        (address tokenIn, address tokenOut, uint32 index, address payer) = abi
            .decode(data, (address, address, uint32, address));
        address _pool = poolManager.getPool(tokenIn, tokenOut, index);

        // 检查 callback 的合约地址是否是 Pool
        require(_pool == msg.sender, "Invalid callback caller");

        uint256 amountToPay = amount0Delta > 0
            ? uint256(amount0Delta)
            : uint256(amount1Delta);
        // payer 是 address(0)，这是一个用于预估 token 的请求（quoteExactInput or quoteExactOutput）
        // 参考代码 https://github.com/Uniswap/v3-periphery/blob/main/contracts/lens/Quoter.sol#L38
        if (payer == address(0)) {
            assembly {
                let ptr := mload(0x40)
                mstore(ptr, amount0Delta)
                mstore(add(ptr, 0x20), amount1Delta)
                revert(ptr, 64)
            }
        }

        if (amountToPay == 0) {
            return;
        }

        // 若 payer 为 Router，则从 Router 当前余额中支付（用于 wrapETH -> swap 组合路径）。
        if (payer == address(this)) {
            TransferHelper.safeTransfer(tokenIn, _pool, amountToPay);
            return;
        }

        // 若支付 token 为 WETH9 且 Router 当前持有 ETH，可在回调内即时包装后支付。
        if (tokenIn == WETH9 && address(this).balance >= amountToPay) {
            IWETH9(WETH9).deposit{value: amountToPay}();
            TransferHelper.safeTransfer(tokenIn, _pool, amountToPay);
            return;
        }

        // 普通 ERC20 支付路径：从 payer 拉取 tokenIn 到池子。
        TransferHelper.safeTransferFrom(tokenIn, payer, _pool, amountToPay);
    }
}
