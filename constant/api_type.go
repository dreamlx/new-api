package constant

const (
	APITypeOpenAI = iota
	APITypeAnthropic
	APITypePaLM
	APITypeBaidu
	APITypeZhipu
	APITypeAli
	APITypeXunfei
	APITypeAIProxyLibrary
	APITypeTencent
	APITypeGemini
	APITypeZhipuV4
	APITypeOllama
	APITypePerplexity
	APITypeAws
	APITypeCohere
	APITypeDify
	APITypeJina
	APITypeCloudflare
	APITypeSiliconFlow
	APITypeVertexAi
	APITypeMistral
	APITypeDeepSeek
	APITypeMokaAI
	APITypeVolcEngine
	APITypeBaiduV2
	APITypeOpenRouter
	APITypeXinference
	APITypeXai
	APITypeCoze
	APITypeJimeng
	APITypeMoonshot
	APITypeSubmodel
	APITypeMiniMax
	APITypeReplicate
	APITypeCodex      // 34
	_                 // 35: reserved
	_                 // 36: reserved
	_                 // 37: reserved
	_                 // 38: reserved
	_                 // 39: reserved
	_                 // 40: reserved
	_                 // 41: reserved
	_                 // 42: reserved
	_                 // 43: reserved
	_                 // 44: reserved
	_                 // 45: reserved
	_                 // 46: reserved
	_                 // 47: reserved
	_                 // 48: reserved
	_                 // 49: reserved
	_                 // 50: reserved
	_                 // 51: reserved
	_                 // 52: reserved
	_                 // 53: reserved
	_                 // 54: reserved
	_                 // 55: reserved
	_                 // 56: reserved
	_                 // 57: reserved
	APITypeOspreyAI       // 58
	_                     // 59: removed (happyhorse)
	_                     // 60: removed (seedance)
	APITypeAdvancedCustom // 61
	APITypeSub2API        // 62
	APITypeNewAPI         // 63
	// APITypeProviderPlugin serves a task plugin channel (type 64 in our
	// renumbering, upstream 61) whose plugin has relay routes;
	// ChannelType2APIType never returns it.
	APITypeProviderPlugin // 64
	APITypeDummy          // this one is only for count, do not add any channel after this
)
