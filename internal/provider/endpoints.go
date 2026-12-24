package provider

// Provider base URLs shared by the catalog templates, local-tool discovery
// and default query clients. Keep this file as the single source of truth so
// a provider endpoint cannot drift between those layers.
const (
	EndpointOpenCode = "https://opencode.ai/zen/go/v1"
	EndpointClaude   = "https://api.anthropic.com"
	EndpointCodex    = "https://chatgpt.com"
	EndpointArk      = "https://ark.cn-beijing.volces.com"

	// EndpointCodexResponsesPath is the official Codex Responses API path
	// used by the explicit `codex eval` diagnostic command. Quota queries use
	// the same base endpoint with /backend-api/wham/usage.
	EndpointCodexResponsesPath = "/backend-api/codex/responses"

	EndpointDeepSeek          = "https://api.deepseek.com"
	EndpointDeepSeekPlatform  = "https://platform.deepseek.com"
	EndpointKimi              = "https://api.kimi.com"
	EndpointMiniMaxGlobal     = "https://api.minimax.io"
	EndpointMiniMaxChina      = "https://api.minimaxi.com"
	EndpointMiniMaxBalance    = "https://www.minimaxi.com"
	EndpointMoonshotChina     = "https://api.moonshot.cn"
	EndpointMoonshotGlobal    = "https://api.moonshot.ai"
	EndpointOpenRouter        = "https://openrouter.ai/api/v1"
	EndpointSiliconFlowChina  = "https://api.siliconflow.cn"
	EndpointSiliconFlowGlobal = "https://api.siliconflow.com"
	EndpointZaiGlobal         = "https://api.z.ai"
	EndpointZaiChina          = "https://open.bigmodel.cn"
)
