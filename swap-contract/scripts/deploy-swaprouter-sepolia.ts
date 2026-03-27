import hre from "hardhat";

async function main() {
  const poolManager = process.env.POOL_MANAGER_ADDRESS as `0x${string}` | undefined;
  const weth9 = (process.env.WETH9_ADDRESS ||
    "0x3344bbdceb8f6fb52de759c127e4a44efb40432a") as `0x${string}`;

  if (!poolManager) {
    throw new Error("请先设置 POOL_MANAGER_ADDRESS");
  }

  const swapRouter = await hre.viem.deployContract("SwapRouter", [
    poolManager,
    weth9,
  ]);

  console.log("SwapRouter:", swapRouter.address);
  console.log("poolManager:", poolManager);
  console.log("weth9:", weth9);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
