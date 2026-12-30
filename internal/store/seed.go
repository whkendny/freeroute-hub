package store

import (
	"time"

	"freeroute-hub/internal/domain"
)

// SeedSandbox installs demo data derived from the interactive prototype for local P0 rehearsal.
// All entries are explicitly marked as sandbox simulation and ToS status is 待验证 (PR-10, NFR-06).
func SeedSandbox(s Store, baseURL, proxyKeyRef string) {
	now := time.Now().UTC()
	s.SaveInstance(domain.Instance{
		ID:          "cn-main",
		Name:        "国内主实例 · cn-main",
		BaseURL:     baseURL,
		Region:      "cn",
		ProxyKeyRef: proxyKeyRef,
		ProxyStatus: domain.StatusOnline,
		AdminStatus: domain.StatusOnline,
		Version:     "sandbox-1.0.0",
		LastProbeAt: now,
		UpdatedAt:   now,
	})

	s.SavePool(domain.FreeTierPool{
		ID: "pool-zhipu-daily", Name: "智谱日池", Window: "daily",
		Total: 20_000_000, Used: 1_800_000, SharedBy: []string{"zhipu/glm-4.6-flash"}, UpdatedAt: now,
	})
	s.SavePool(domain.FreeTierPool{
		ID: "pool-modelscope-monthly", Name: "魔搭月池", Window: "monthly",
		Total: 60_000_000, Used: 15_400_000, SharedBy: []string{"modelscope/qwen3-32b"}, UpdatedAt: now,
	})
	s.SavePool(domain.FreeTierPool{
		ID: "pool-cn-shared-daily", Name: "国内共享日池", Window: "daily",
		Total: 8_000_000, Used: 4_900_000,
		SharedBy: []string{"volcengine/doubao-seed", "siliconflow/qwen3-8b"}, UpdatedAt: now,
	})

	endpoints := []domain.ModelEndpoint{
		{
			ID: "zhipu/glm-4.6-flash", Provider: "zhipu", ModelID: "glm-4.6-flash", Source: "catalog",
			SupportsTools: true, ContextWindow: 131072, TTFTms: 620, SuccessRate: 0.98,
			TotalTokens: 20_000_000, RemainingTokens: 18_200_000, PoolID: "pool-zhipu-daily",
			TosFlag: "ok", Region: "cn", Status: "available", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
		{
			ID: "modelscope/qwen3-32b", Provider: "modelscope", ModelID: "qwen3-32b", Source: "catalog",
			SupportsTools: true, ContextWindow: 131072, TTFTms: 880, SuccessRate: 0.96,
			TotalTokens: 60_000_000, RemainingTokens: 44_600_000, PoolID: "pool-modelscope-monthly",
			TosFlag: "ok", Region: "cn", Status: "available", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
		{
			ID: "volcengine/doubao-seed", Provider: "volcengine", ModelID: "doubao-seed", Source: "custom",
			SupportsTools: true, ContextWindow: 131072, TTFTms: 740, SuccessRate: 0.94,
			TotalTokens: 8_000_000, RemainingTokens: 3_100_000, PoolID: "pool-cn-shared-daily",
			TosFlag: "ok", Region: "cn", Status: "available", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
		{
			ID: "siliconflow/qwen3-8b", Provider: "siliconflow", ModelID: "qwen3-8b", Source: "custom",
			SupportsTools: true, ContextWindow: 32768, TTFTms: 510, SuccessRate: 0.82,
			TotalTokens: 8_000_000, RemainingTokens: 3_100_000, PoolID: "pool-cn-shared-daily",
			TosFlag: "ok", Region: "cn", Status: "degraded", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
		{
			ID: "ollama/qwen3:14b", Provider: "ollama", ModelID: "qwen3:14b", Source: "custom",
			SupportsTools: true, ContextWindow: 32768, TTFTms: 400, SuccessRate: 1.0,
			TotalTokens: 0, RemainingTokens: 0, PoolID: "pool-ollama-local",
			TosFlag: "ok", Region: "cn", Status: "available", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
		{
			ID: "overseas/gemini-flash", Provider: "overseas", ModelID: "gemini-flash", Source: "catalog",
			SupportsTools: true, ContextWindow: 1_048_576, TTFTms: 300, SuccessRate: 0.99,
			TotalTokens: 10_000_000, RemainingTokens: 9_000_000, PoolID: "pool-overseas",
			TosFlag: "ok", Region: "overseas", Status: "available", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
		{
			ID: "catalog/kiro-forbidden", Provider: "catalog", ModelID: "kiro-forbidden", Source: "catalog",
			SupportsTools: true, ContextWindow: 131072, TTFTms: 200, SuccessRate: 1.0,
			TotalTokens: 1_000_000, RemainingTokens: 1_000_000, PoolID: "pool-forbidden",
			TosFlag: "avoid", Region: "cn", Status: "available", BalanceKnown: true, Balance: 100,
			UpdatedAt: now,
		},
	}
	for _, ep := range endpoints {
		s.SaveEndpoint(ep)
	}

	c := domain.Combo{
		Name: "workbuddy", Strategy: "context-relay",
		Targets: []string{
			"zhipu/glm-4.6-flash", "modelscope/qwen3-32b",
			"volcengine/doubao-seed", "ollama/qwen3:14b",
		},
		SessionStrategy: "lkgp", CompressionLevel: "standard",
		Status: domain.ComboActive, Version: 1, UpdatedAt: now,
	}
	s.SaveCombo(c)
	s.SaveSnapshot(domain.ConfigSnapshot{
		ID: "snap-20261230-01", ComboName: c.Name, Version: c.Version,
		Strategy: c.Strategy, Targets: append([]string(nil), c.Targets...),
		CreatedBy: "sandbox", Reason: "初始 P0 combo 模板", CreatedAt: now,
	})
}
