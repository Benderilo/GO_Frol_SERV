package maxbot

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
)

// Проверка ИИ по кнопке из приложения: бот задаёт короткий вопрос и
// возвращает ответ, чтобы было видно, что модель отвечает.

// TestAI спрашивает модель и возвращает её ответ.
func (s *Service) TestAI(ctx context.Context) (string, error) {
	if s == nil || s.Bot == nil || s.ai == nil {
		return "", errors.New("ИИ не настроен")
	}
	r, err := s.ai.Think(ctx, "Ответь одним коротким предложением, что ты работаешь.", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(r.Reply), nil
}

// AIConfigured — настроен ли ИИ (есть адрес и модель).
func (s *Service) AIConfigured() bool {
	return s != nil && s.Bot != nil && s.ai != nil
}

// AIWorking — последний ответ модели был успешным.
func (s *Service) AIWorking() bool {
	return s != nil && s.Bot != nil && atomic.LoadInt32(&s.Bot.aiWorks) == 1
}

// Webhook — бот забрал события по вебхуку, а не опросом.
func (s *Service) Webhook() bool { return s != nil && s.hookURL != "" }
