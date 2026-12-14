package embedded

import (
	"bytes"

	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// prepareCodexExecutionRequest 固定 Codex 客户端头。Responses 出站只删
// input 里 reasoning 条目的输出侧 status，其余字段保持原字节。
func prepareCodexExecutionRequest(request ExecuteRequest) ExecuteRequest {
	request.Headers = normalizedCodexHeaders(request.Headers)
	if sdktranslator.FromString(request.Format) != sdktranslator.FormatOpenAIResponse {
		return request
	}
	sameBody := len(request.OriginalRequest) > 0 && bytes.Equal(request.OriginalRequest, request.Payload)
	request.Payload = stripCodexReasoningStatus(request.Payload)
	if sameBody {
		request.OriginalRequest = request.Payload
	} else {
		request.OriginalRequest = stripCodexReasoningStatus(request.OriginalRequest)
	}
	return request
}

func stripCodexReasoningStatus(raw []byte) []byte {
	input := gjson.GetBytes(raw, "input")
	if !input.Exists() {
		return raw
	}
	if input.IsArray() {
		return stripCodexReasoningStatusArray(raw, input)
	}
	if input.IsObject() && isCodexReasoningWithStatus(input) {
		if updated, err := sjson.DeleteBytes(raw, "input.status"); err == nil {
			return updated
		}
	}
	return raw
}

func stripCodexReasoningStatusArray(raw []byte, input gjson.Result) []byte {
	hasTarget := false
	input.ForEach(func(_, item gjson.Result) bool {
		if isCodexReasoningWithStatus(item) {
			hasTarget = true
			return false
		}
		return true
	})
	if !hasTarget {
		return raw
	}
	rebuilt := make([]byte, 0, len(input.Raw))
	rebuilt = append(rebuilt, '[')
	first := true
	changed := false
	input.ForEach(func(_, item gjson.Result) bool {
		if !first {
			rebuilt = append(rebuilt, ',')
		}
		first = false
		if isCodexReasoningWithStatus(item) {
			if updated, err := sjson.DeleteBytes([]byte(item.Raw), "status"); err == nil {
				rebuilt = append(rebuilt, updated...)
				changed = true
				return true
			}
		}
		rebuilt = append(rebuilt, item.Raw...)
		return true
	})
	if !changed {
		return raw
	}
	rebuilt = append(rebuilt, ']')
	updated, err := sjson.SetRawBytes(raw, "input", rebuilt)
	if err != nil {
		return raw
	}
	return updated
}

func isCodexReasoningWithStatus(item gjson.Result) bool {
	return item.Get("type").String() == "reasoning" && item.Get("status").Exists()
}
