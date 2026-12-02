package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"configflow/internal/auth"
	"configflow/internal/authstore"
	"configflow/internal/repo"
	"configflow/internal/store"
)

const accountCommandNote = `
在运行面板的机器或容器里执行。修改后，所有已登录的浏览器需要重新登录。
账号由环境变量 ADMIN_USERNAME、ADMIN_PASSWORD 管理时，请修改容器配置，
这些命令不会生效。
`

const resetPasswordUsage = `用法：configflow reset-password [选项]

重置面板登录密码，用户名不变（还没有账号时创建 admin），例如：
  docker exec -it config-flow configflow reset-password

选项：
  --password-stdin   从标准输入读取新密码（默认生成随机密码并显示）
  --disable          删除登录账号，关闭登录
` + accountCommandNote

const resetUsernameUsage = `用法：configflow reset-username 新用户名

修改面板登录用户名，密码不变，例如：
  docker exec -it config-flow configflow reset-username owner
` + accountCommandNote

// openAccounts refuses environment-managed login and opens the account table
// of DATA_DIR's database.
func openAccounts() (*authstore.Store, error) {
	if os.Getenv("ADMIN_USERNAME") != "" && os.Getenv("ADMIN_PASSWORD") != "" {
		return nil, auth.ErrEnvManaged
	}
	dataDir, err := repo.ResolveDataDir(repo.DataDir())
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, store.Filename)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("找不到面板数据库 %s，请确认 DATA_DIR：%w", path, err)
	}
	return authstore.Open(path)
}

func commandFailed(stderr io.Writer, err error) int {
	if errors.Is(err, auth.ErrEnvManaged) {
		fmt.Fprintln(stderr, err.Error())
	} else {
		fmt.Fprintln(stderr, "修改失败："+err.Error())
	}
	return 1
}

// runResetPassword runs "configflow reset-password [options]" (args are the
// options) and returns the exit code.
func runResetPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, resetPasswordUsage) }
	fromStdin := flags.Bool("password-stdin", false, "")
	disable := flags.Bool("disable", false, "")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprint(stderr, resetPasswordUsage)
		return 2
	}
	if err := resetPassword(*fromStdin, *disable, stdin, stdout); err != nil {
		return commandFailed(stderr, err)
	}
	return 0
}

func resetPassword(fromStdin, disable bool, stdin io.Reader, stdout io.Writer) error {
	accounts, err := openAccounts()
	if err != nil {
		return err
	}
	defer accounts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if disable {
		if err := accounts.ClearAccount(ctx); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "已删除登录账号并关闭登录，几秒后生效；任何能打开面板的人都可以直接使用。")
		return nil
	}
	current, err := accounts.Account(ctx)
	if err != nil {
		return err
	}
	username := current.Username
	if username == "" {
		username = "admin"
	}
	password, generated := "", false
	if fromStdin {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		password = strings.TrimRight(line, "\r\n")
	} else {
		password, generated = randomPassword(), true
	}
	if message := auth.ValidateAccount(username, password); message != "" {
		return errors.New(message)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if _, err := accounts.SetAccount(ctx, username, hash); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "已重置登录密码，几秒后生效。\n用户名：%s\n", username)
	if generated {
		fmt.Fprintf(stdout, "新密码：%s\n登录后可在「系统设置 → 登录与安全」改成自己的密码。\n", password)
	}
	return nil
}

// runResetUsername runs "configflow reset-username <new name>".
func runResetUsername(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fmt.Fprint(stderr, resetUsernameUsage)
		return 2
	}
	if err := resetUsername(args[0], stdout); err != nil {
		return commandFailed(stderr, err)
	}
	return 0
}

func resetUsername(username string, stdout io.Writer) error {
	accounts, err := openAccounts()
	if err != nil {
		return err
	}
	defer accounts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	current, err := accounts.Account(ctx)
	if err != nil {
		return err
	}
	if !current.Set() {
		return errors.New("还没有登录账号，请先执行 configflow reset-password 设置密码")
	}
	// The password is kept; any long enough placeholder passes the length rule.
	if message := auth.ValidateAccount(username, "unchanged"); message != "" {
		return errors.New(message)
	}
	if _, err := accounts.SetAccount(ctx, username, current.PasswordHash); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "已把登录用户名改为 %s，密码不变，几秒后生效。\n", username)
	return nil
}

// randomPassword is 16 characters without look-alike letters.
func randomPassword() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}
