import { HardhatUserConfig } from "hardhat/config";
import "@nomicfoundation/hardhat-toolbox-viem";
import "@nomicfoundation/hardhat-verify";
import "hardhat-gas-reporter"

const config: HardhatUserConfig = {
  solidity: {
    version: "0.8.24",
    settings: {
      optimizer: {
        enabled: true,
        runs: 200,
      },
    },
  },
  defaultNetwork: "hardhat",
  networks: {
    localhost: {
      url: "http://127.0.0.1:8545",
      // accounts: ["c3403525339818ca6d633b409c2f8e31d24250b303f97311b3e2b3bc73516c1f"],
    },
    sepolia: {
      url: "https://eth-sepolia.g.alchemy.com/v2/EykKv3BK7V4UWchOj2M9l",
      accounts: ["c3403525339818ca6d633b409c2f8e31d24250b303f97311b3e2b3bc73516c1f"], // 替换为你的钱包私钥
    },
  },
  // 使用单 API Key 启用 Etherscan API V2（V1 已弃用）
  etherscan: {
    apiKey: process.env.ETHERSCAN_API_KEY || "5FCIE4WK4IU1DNCAGGBXNZJPK49YMIS5FT",
  },
};

module.exports = {
  default: config,
  gasReporter: {
    enable : true,
    currency: '$'
  }
}
