package xhscli

import (
	"encoding/json"
	"testing"
)

func TestParseStatePayload(t *testing.T) {
	payload := `{"data":{"items":[{"id":"x1","xsec_token":"tok","model_type":"note","note_card":{
      "note_id":"x1","display_title":"SSR 标题","user":{"nickname":"SSR 作者","user_id":"u1"},
      "interact_info":{"liked_count":"7"},"cover":{"url_default":"https://img.example/c.jpg"}}}]}}`
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := parseStatePayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "x1" || notes[0].Title != "SSR 标题" ||
		notes[0].Author != "SSR 作者" || notes[0].Likes != 7 || notes[0].Cover != "https://img.example/c.jpg" {
		t.Fatalf("notes = %+v", notes)
	}
}

func TestParseStatePayloadNoteDetail(t *testing.T) {
	payload := `{"data":{"note":{"note_id":"n1","xsec_token":"tok","title":"详情标题",
      "desc":"完整正文内容","type":"normal","user":{"nickname":"作者"},
      "image_list":[{"url_default":"https://img.example/1.jpg"}]}}}`
	raw, _ := json.Marshal(payload)
	notes, err := parseStatePayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].Title != "详情标题" || notes[0].Desc != "完整正文内容" ||
		len(notes[0].Images) != 1 || notes[0].Cover != "https://img.example/1.jpg" {
		t.Fatalf("notes = %+v", notes)
	}
}
