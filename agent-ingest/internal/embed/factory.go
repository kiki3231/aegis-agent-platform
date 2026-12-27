package embed

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/agent-platform/agent-ingest/internal/config"
)

// NewFromConfig 按配置选择 openai 或 mock 客户端。
func NewFromConfig(cfg *config.Config, log *slog.Logger) (Client, error) {
	if log == nil {
		log = slog.Default()
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.EmbedMode))
	if mode == "" || mode == "auto" {
		if cfg.EmbedAPIKey != "" && cfg.EmbedBaseURL != "" {
			mode = "openai"
		} else {
			mode = "mock"
		}
	}
	switch mode {
	case "mock":
		log.Warn("embed_client", "mode", "mock", "dims", cfg.EmbedDims,
			"hint", "未配置 EMBED_API_KEY/EMBED_BASE_URL，使用确定性 Mock 向量（仅联调）")
		return NewMockClient(cfg.EmbedDims), nil
	case "openai":
		if cfg.EmbedBaseURL == "" || cfg.EmbedAPIKey == "" {
			return nil, fmt.Errorf("EMBED_MODE=openai 需要 EMBED_BASE_URL 与 EMBED_API_KEY")
		}
		log.Info("embed_client", "mode", "openai", "base_url", cfg.EmbedBaseURL,
			"model", cfg.EmbedModel, "dims", cfg.EmbedDims)
		return NewOpenAIClient(cfg.EmbedBaseURL, cfg.EmbedAPIKey, cfg.EmbedModel, cfg.EmbedDims, cfg.EmbedBatchSize), nil
	default:
		return nil, fmt.Errorf("unknown EMBED_MODE %q (openai|mock)", mode)
	}
}
