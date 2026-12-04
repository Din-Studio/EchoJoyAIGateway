package bifrost

import "bytes"

// Bifrost v1.14.1 对整份 Vertex JSON 改写资源路径。用等价的 JSON 转义保留用户内容。
// 这些字面串都以字母开头，结尾的斜杠不可能已经转义。
func escapeVertexEmbeddingResources(body []byte) []byte {
	for _, prefix := range []string{"models", "projects", "locations"} {
		if raw := []byte(prefix + "/"); bytes.Contains(body, raw) {
			body = bytes.ReplaceAll(body, raw, []byte(prefix+`\/`))
		}
	}
	return body
}
