package auth

const (
	msgLoginFailure       = "登录失败。原始错误：%s"
	msgLoginDisabled      = "当前未开启登录验证。"
	msgInvalidCredentials = "用户名或密码错误，请重新输入。"
	msgTooManyAttempts    = "登录失败次数过多，请 %d 秒后再试。"
	msgCurrentPassword    = "当前密码不正确。"
	msgLoginTurnedOff     = "已关闭登录，任何能打开面板的人都可以直接使用。"
)
