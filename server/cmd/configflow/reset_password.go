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

const resetUsage = `用法：configflow reset-password [选项]

重置面板登录账号，在运行面板的机器或容器里执行，例如：
  docker exec -it config-flow configflow reset-password

选项：
  --username 名称    同时改用户名（默认保留原用户名，没有账号时为 admin）
  --password-stdin   从标准输入读取新密码（默认生成随机密码并显示）
  --disable          删除登录账号，关闭登录

修改后，所有已登录的浏览器需要重新登录。账号由环境变量 ADMIN_USERNAME、
ADMIN_PASSWORD 管理时，请修改容器配置，这条命令不会生效。
`

// runResetPassword runs "configflow reset-password [options]" (args are the
// options) and returns the exit code.
func runResetPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, resetUsage) }
	username := flags.String("username", "", "")
	fromStdin := flags.Bool("password-stdin", false, "")
	disable := flags.Bool("disable", false, "")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprint(stderr, resetUsage)
		return 2
	}
	if os.Getenv("ADMIN_USERNAME") != "" && os.Getenv("ADMIN_PASSWORD") != "" {
		fmt.Fprintln(stderr, auth.ErrEnvManaged.Error())
		return 1
	}
	if err := resetPassword(*username, *fromStdin, *disable, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, "重置失败："+err.Error())
		return 1
	}
	return 0
}

func resetPassword(username string, fromStdin, disable bool, stdin io.Reader, stdout io.Writer) error {
	dataDir, err := repo.ResolveDataDir(repo.DataDir())
	if err != nil {
		return err
	}
	path := filepath.Join(dataDir, store.Filename)
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("找不到面板数据库 %s，请确认 DATA_DIR：%w", path, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	accounts, err := authstore.Open(path)
	if err != nil {
		return err
	}
	defer accounts.Close()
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
	if username == "" {
		username = current.Username
	}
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
	fmt.Fprintf(stdout, "已重置登录账号，几秒后生效。\n用户名：%s\n", username)
	if generated {
		fmt.Fprintf(stdout, "新密码：%s\n登录后可在「系统设置 → 登录与安全」改成自己的密码。\n", password)
	}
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
