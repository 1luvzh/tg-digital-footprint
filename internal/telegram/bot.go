package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"tg-digital-footprint/internal/checker"
	"tg-digital-footprint/internal/models"
)

var validUsername = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,39}$`)

type Bot struct {
	token   string
	baseURL string
	client  *http.Client
	scanner *checker.Scanner
}

func NewBot(token string, scanner *checker.Scanner) *Bot {
	return &Bot{
		token:   token,
		baseURL: "https://api.telegram.org/bot" + token,
		client:  &http.Client{Timeout: 35 * time.Second},
		scanner: scanner,
	}
}

type updateResponse struct {
	OK     bool     `json:"ok"`
	Result []update `json:"result"`
}

type update struct {
	UpdateID int      `json:"update_id"`
	Message  *message `json:"message"`
}

type message struct {
	Chat struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	Text string `json:"text"`
}

func (b *Bot) Run(ctx context.Context) error {
	offset := 0
	fmt.Println("OSINT-бот запущен и ждёт команды...")

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		updates, err := b.getUpdates(ctx, offset)
		if err != nil {
			fmt.Printf("Ошибка получения обновлений: %v\n", err)
			time.Sleep(3 * time.Second)
			continue
		}

		for _, upd := range updates {
			offset = upd.UpdateID + 1
			if upd.Message == nil || strings.TrimSpace(upd.Message.Text) == "" {
				continue
			}
			go b.handleMessage(ctx, upd.Message.Chat.ID, upd.Message.Text)
		}
	}
}

func (b *Bot) handleMessage(ctx context.Context, chatID int64, text string) {
	trimmed := strings.TrimSpace(text)

	switch {
	case trimmed == "/start" || trimmed == "/help":
		help := "🕵️ *Digital Footprint OSINT Bot*\n\n" +
			"Инструмент для анализа открытого цифрового следа по никнейму (только публичные источники).\n\n" +
			"*Команды:*\n" +
			"`/check username` — проверить никнейм по площадкам и публичному профилю GitHub\n\n" +
			"*Пример:* `/check torvalds`"
		_ = b.sendMessage(chatID, help)

	case strings.HasPrefix(trimmed, "/check"):
		parts := strings.Fields(trimmed)
		if len(parts) < 2 {
			_ = b.sendMessage(chatID, "Укажи никнейм после команды. Пример: `/check torvalds`")
			return
		}

		target := strings.TrimPrefix(parts[1], "@")
		if !validUsername.MatchString(target) {
			_ = b.sendMessage(chatID, "Некорректный формат никнейма. Допустимы латиница, цифры, `.`, `_`, `-` (от 2 до 39 символов).")
			return
		}

		_ = b.sendMessage(chatID, fmt.Sprintf("🔎 Запускаю разведку по открытым источникам для `%s`...", target))

		scanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()

		report := b.scanner.ScanUsername(scanCtx, target)
		_ = b.sendMessage(chatID, formatReport(report))

	default:
		_ = b.sendMessage(chatID, "Неизвестная команда. Используй `/check <username>` или `/help`.")
	}
}

func formatReport(r models.FootprintReport) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📂 *OSINT-досье по нику:* `%s`\n\n", r.Username))

	if r.GitHub.Found {
		sb.WriteString("🐙 *GitHub (открытый профиль):*\n")
		if r.GitHub.Name != "" {
			sb.WriteString(fmt.Sprintf("• Имя: %s\n", r.GitHub.Name))
		}
		if r.GitHub.Bio != "" {
			sb.WriteString(fmt.Sprintf("• Bio: %s\n", r.GitHub.Bio))
		}
		if r.GitHub.Location != "" {
			sb.WriteString(fmt.Sprintf("• Локация: %s\n", r.GitHub.Location))
		}
		if r.GitHub.Company != "" {
			sb.WriteString(fmt.Sprintf("• Компания: %s\n", r.GitHub.Company))
		}
		if r.GitHub.Blog != "" {
			sb.WriteString(fmt.Sprintf("• Сайт/ссылка: %s\n", r.GitHub.Blog))
		}
		sb.WriteString(fmt.Sprintf("• Репозитории: %d | Подписчики: %d\n", r.GitHub.PublicRepos, r.GitHub.Followers))
		if len(r.GitHub.CreatedAt) >= 10 {
			sb.WriteString(fmt.Sprintf("• Дата регистрации: %s\n", r.GitHub.CreatedAt[:10]))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("🌐 *Найденные аккаунты на площадках:*\n")
	foundCount := 0
	for _, s := range r.SiteResults {
		if s.Found {
			foundCount++
			sb.WriteString(fmt.Sprintf("✅ *%s:* %s\n", s.Site, s.URL))
		}
	}

	if foundCount == 0 {
		sb.WriteString("• Прямых совпадений по списку площадок не обнаружено.\n")
	}

	sb.WriteString(fmt.Sprintf("\n📊 Итого найдено профилей: *%d из %d*", foundCount, len(r.SiteResults)))
	return sb.String()
}

func (b *Bot) getUpdates(ctx context.Context, offset int) ([]update, error) {
	url := fmt.Sprintf("%s/getUpdates?timeout=25&offset=%d", b.baseURL, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var parsed updateResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if !parsed.OK {
		return nil, fmt.Errorf("telegram API вернул ok=false")
	}
	return parsed.Result, nil
}

func (b *Bot) sendMessage(chatID int64, text string) error {
	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"parse_mode":               "Markdown",
		"disable_web_page_preview": true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := b.client.Post(b.baseURL+"/sendMessage", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}