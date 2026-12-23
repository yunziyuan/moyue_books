package handlers

import (
	"encoding/json"
	"testing"

	"my-books/backend/models"
	"my-books/backend/services/booksource"
)

// 内置源与自定义源都必须下发稳定的 key，供前端开关与勾选绑定
func TestBookSourceDTOKey(t *testing.T) {
	for _, b := range booksource.Builtins {
		dto := builtinDTO(b, true)
		if dto.Key != b.ID {
			t.Fatalf("builtin %s key = %q", b.ID, dto.Key)
		}
		data, err := json.Marshal(dto)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		if m["key"] != b.ID {
			t.Fatalf("builtin %s JSON missing key: %s", b.ID, data)
		}
		if dto.ID != 0 {
			t.Fatalf("builtin %s should have zero numeric ID", b.ID)
		}
	}
	custom := customDTO(models.BookSource{ID: 12, Name: "My OPDS", URL: "https://example.com/opds", Enabled: true})
	if custom.Key != "12" || custom.ID != 12 {
		t.Fatalf("custom key = %q, id = %d", custom.Key, custom.ID)
	}
}
