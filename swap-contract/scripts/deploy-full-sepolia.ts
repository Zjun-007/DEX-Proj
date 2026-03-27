import hre from "hardhat";

async function main() {
  const weth9 = (process.env.WETH9_ADDRESS ||
    "0x3344bbdceb8f6fb52de759c127e4a44efb40432a") as `0x${string}`;

  const poolManager = await hre.viem.deployContract("PoolManager");
  const positionManager = await hre.viem.deployContract("PositionManager", [
    poolManager.address,
  ]);
  const swapRouter = await hre.viem.deployContract("SwapRouter", [
    poolManager.address,
    weth9,
  ]);
  const metaNodeManager = await hre.viem.deployContract("MetaNodeManager", [
    poolManager.address,
    positionManager.address,
    swapRouter.address,
  ]);

  console.log("PoolManager:", poolManager.address);
  console.log("PositionManager:", positionManager.address);
  console.log("SwapRouter:", swapRouter.address);
  console.log("MetaNodeManager:", metaNodeManager.address);
  console.log("WETH9:", weth9);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
