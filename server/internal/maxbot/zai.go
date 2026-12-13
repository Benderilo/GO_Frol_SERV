package maxbot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Benderilo/GO_Frol_SERV/internal/store"
)

// zai — провайдер z.ai (GLM): API совместим с OpenAI (/chat/completions).
// Отдельный клиент, потому что у Ollama свой формат запроса и ответа.
type zai struct {
	url, key, model string
	http            *http.Client
}

func newZai(url, key, model string, timeout time.Duration) *zai {
	return &zai{url: strings.TrimRight(url, "/"), key: key, model: model, http: &http.Client{Timeout: timeout}}
}

func (z *zai) Think(ctx context.Context, system string, history []store.ChatTurn) (aiReply, error) {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	msgs := []msg{{Role: "system", Content: system}}
	for _, t := range history {
		msgs = append(msgs, msg{Role: t.Role, Content: t.Text})
	}
	raw, err := json.Marshal(map[string]any{
		"model":    z.model,
		"messages": msgs,
		"stream":   false,
		"temperature": 0.4,
		"response_format": map[string]any{"type": "json_object"},
	})
	if err != nil {
		return aiReply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, z.url+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return aiReply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if z.key != "" {
		req.Header.Set("Authorization", "Bearer "+z.key)
	}
	resp, err := z.http.Do(req)
	if err != nil {
		return aiReply{}, fmt.Errorf("ИИ: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return aiReply{}, fmt.Errorf("ИИ: %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return aiReply{}, fmt.Errorf("ИИ: разбор ответа: %w", err)
	}
	if len(out.Choices) == 0 {
		return aiReply{}, fmt.Errorf("ИИ: пустой ответ")
	}
	return parseReply(out.Choices[0].Message.Content)
}
