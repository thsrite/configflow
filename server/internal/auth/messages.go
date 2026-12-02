package auth

const (
	msgJWTSecretUnset       = "未设置"
	msgJWTSecretPlaceholder = "使用示例占位值"
	msgJWTSecretShort       = "少于 32 字节"
	msgJWTSecretRandom      = "JWT_SECRET_KEY %s，且无法保存面板自动生成的签名密钥，已使用本次启动的随机密钥；重启后需重新登录。"
	msgAccountReadFailed    = "读取面板登录账号失败，沿用上次读取的结果：%v"
	msgUsernameLength       = "用户名需要 1–64 个字符。"
	msgUsernameSpace        = "用户名不能包含空格或控制字符。"
	msgPasswordLength       = "密码需要 8–128 个字符。"
	msgEnvManaged           = "登录账号由环境变量 ADMIN_USERNAME、ADMIN_PASSWORD 管理，请修改容器配置后重建容器。"
	msgNoAccountStore       = "登录账号存储尚未就绪。"
	msgExpired              = "登录已过期，请重新登录。"
	msgInvalid              = "登录凭据无效，请重新登录。原始错误："
	msgMissingCredentials   = "缺少有效的登录凭据，请重新登录。"
	msgSessionInvalid       = "登录已失效，请重新登录。"
	msgLoginRequired        = "请先登录后再操作。"
)

type failure struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Error   string `json:"error"`
}
