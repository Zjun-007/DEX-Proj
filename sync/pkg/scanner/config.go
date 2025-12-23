package scanner

// Config 定义了扫描器需要的配置接口
// 这样可以让 scanner 包不依赖 main 包的 Config 类型
type Config struct {
	Infura struct {
		Url        string
		StartBlock int64
	}
	Contracts struct {
		PoolManager     string
		PositionManager string
		SwapRouter      string
	}
	Tokens struct {
		MNTokenA string
		MNTokenB string
		MNTokenC string
		MNTokenD string
	}
}

