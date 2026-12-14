package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"golang.org/x/term"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "guiche-admin:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 || os.Args[1] != "bootstrap-admin" {
		return errors.New("usage: guiche-admin bootstrap-admin")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("administrator bootstrap requires an interactive terminal")
	}

	databaseURL := strings.TrimSpace(os.Getenv("GQ_DATABASE_URL"))
	if databaseURL == "" {
		return errors.New("GQ_DATABASE_URL is required")
	}
	username, err := readUsername()
	if err != nil {
		return err
	}
	password, err := readPassword("管理员密码（至少 8 位）: ")
	if err != nil {
		return err
	}
	confirmation, err := readPassword("再次输入管理员密码: ")
	if err != nil {
		return err
	}
	if password != confirmation {
		return errors.New("password confirmation does not match")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return fmt.Errorf("parse database configuration: %w", err)
	}
	poolConfig.MaxConns = 2
	poolConfig.MinConns = 0
	pool, err := pgxpool.NewWithConfig(connectCtx, poolConfig)
	if err != nil {
		return fmt.Errorf("create PostgreSQL connection pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(connectCtx); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}

	repository, err := auth.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	result, err := auth.BootstrapFirstAdministrator(ctx, repository, username, password)
	if err != nil {
		return fmt.Errorf("bootstrap initial administrator: %w", err)
	}

	fmt.Printf("初始管理员创建成功：%s\n", result.User.Username)
	fmt.Printf("默认工作空间 ID：%s\n", result.WorkspaceID)
	fmt.Println("请妥善保存数据库凭据和服务端密钥；本命令不会输出或保存明文密码。")
	return nil
}

func readUsername() (string, error) {
	fmt.Fprint(os.Stderr, "管理员用户名: ")
	value, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, os.ErrClosed) {
		return "", fmt.Errorf("read administrator username: %w", err)
	}
	username := strings.TrimSpace(value)
	if username == "" {
		return "", errors.New("administrator username must not be empty")
	}
	return username, nil
}

func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	value, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password without echo: %w", err)
	}
	return string(value), nil
}
