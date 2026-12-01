package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"tg-digital-footprint/internal/checker"
	"tg-digital-footprint/internal/telegram"
)

func main() {
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" {
		fmt.Fprintln(os.Stderr, "Ошибка: не задана переменная окружения TELEGRAM_BOT_TOKEN")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	scanner := checker.NewScanner()
	bot := telegram.NewBot(token, scanner)

	if err := bot.Run(ctx); err != nil && err != context.Canceled {
		fmt.Fprintf(os.Stderr, "Бот остановлен с ошибкой: %v\n", err)
		os.Exit(1)
	}
}