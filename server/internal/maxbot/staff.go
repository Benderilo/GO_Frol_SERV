package maxbot

import (
	"context"
	"log/slog"
	"strings"
)

// Сотрудник-получатель уведомлений входит в MAX кодом из приложения: код
// приходит боту сообщением, тот связывает его с пишущим и запоминает,
// о чём ему сообщать.

// StaffResolver — то, что боту нужно от HTTP-слоя, чтобы принять код.
type StaffResolver interface {
	// ResolveStaffCode проверяет код. false — код неизвестен или истёк.
	ResolveStaffCode(ctx context.Context, code string) bool
}

// SetStaffResolver даёт боту доступ к кодам, выданным приложением.
func (s *Service) SetStaffResolver(r StaffResolver) { s.Bot.staff = r }

// Name возвращает имя бота в MAX («@…»), если оно известно.
func (s *Service) Name() string {
	if s == nil || s.Bot == nil {
		return ""
	}
	return s.Bot.self.Username
}

// tryStaffCode проверяет, не код ли это входа сотрудника. Возвращает true,
// если сообщение обработано как код.
func (b *Bot) tryStaffCode(ctx context.Context, userID int64, text string) bool {
	code := strings.TrimSpace(text)
	if len(code) < 4 || len(code) > 32 {
		return false
	}
	if b.staff == nil || !b.staff.ResolveStaffCode(ctx, code) {
		return false
	}
	name := strings.TrimSpace(text)
	_ = name
	if _, err := b.crm.CreateStaffRecipient(ctx, userID, ""); err != nil {
		slog.Error("MAX: не удалось закрепить сотрудника", "user", userID, "err", err)
		return true
	}
	b.send(ctx, userID, "Код принят. Теперь я буду сообщать вам о новых заявках и ответах клиентов.", nil)
	return true
}
