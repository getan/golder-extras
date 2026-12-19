package xhscli

import (
	"strings"
	"testing"
)

const feedFixture = `{
  "data": {
    "items": [
      {
        "id": "note1",
        "model_type": "note",
        "xsec_token": "tok1",
        "note_card": {
          "type": "normal",
          "title": "周末露营",
          "desc": "带上帐篷去山里",
          "user": {"user_id": "u1", "nickname": "小明"},
          "interact_info": {
            "liked_count": "1.2万",
            "collected_count": "345",
            "comment_count": "67",
            "share_count": "8"
          },
          "cover": {"url_default": "https://img.example/cover1.jpg"},
          "image_list": [
            {"url_default": "https://img.example/1.jpg"},
            {"url_pre": "https://img.example/2.jpg"}
          ],
          "tag_list": [{"name": "露营"}, {"name": "户外"}],
          "time": 1700000000000
        }
      },
      {
        "id": "hot1",
        "model_type": "hot_query",
        "note_card": {"title": "ignored"}
      },
      {
        "id": "note2",
        "model_type": "note",
        "xsec_token": "tok2",
        "note_card": {
          "type": "video",
          "title": "做饭视频",
          "desc": "十分钟晚餐",
          "user": {"user_id": "u2", "nickname": "小王"},
          "interact_info": {"liked_count": "3.4k", "collected_count": 12},
          "video": {
            "media": {
              "stream": {
                "h264": [
                  {"master_url": "https://video.example/v.mp4"}
                ]
              }
            }
          }
        }
      },
      {
        "id": "note1",
        "model_type": "note",
        "note_card": {"title": "duplicate"}
      }
    ]
  }
}`

func TestParseFeed(t *testing.T) {
	notes, err := ParseFeed([]byte(feedFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("got %d notes, want 2: %+v", len(notes), notes)
	}
	first := notes[0]
	if first.ID != "note1" || first.XsecToken != "tok1" || first.Title != "周末露营" ||
		first.Author != "小明" || first.AuthorID != "u1" {
		t.Fatalf("first = %+v", first)
	}
	if first.Likes != 12000 || first.Collects != 345 || first.Comments != 67 || first.Shares != 8 {
		t.Fatalf("counts = %+v", first)
	}
	if len(first.Images) != 2 || first.Cover != "https://img.example/cover1.jpg" {
		t.Fatalf("media = %+v", first)
	}
	if len(first.Tags) != 2 || first.Tags[0] != "露营" {
		t.Fatalf("tags = %+v", first.Tags)
	}
	if first.URL != "https://www.xiaohongshu.com/explore/note1?xsec_token=tok1&xsec_source=pc_feed" {
		t.Fatalf("url = %q", first.URL)
	}
	if first.PublishedAt.Year() != 2023 {
		t.Fatalf("published = %v", first.PublishedAt)
	}
	second := notes[1]
	if second.ID != "note2" || second.Type != "video" || second.VideoURL != "https://video.example/v.mp4" {
		t.Fatalf("second = %+v", second)
	}
	if second.Likes != 3400 || second.Collects != 12 {
		t.Fatalf("second counts = %+v", second)
	}
}

func TestParseFeedNoteDetail(t *testing.T) {
	body := `{"data":{"note":{"note_id":"n9","title":"详情","desc":"正文",
      "user":{"user_id":"u9","nickname":"作者"},
      "interact_info":{"liked_count":"10","collected_count":"2","comment_count":"3"}}}}`
	notes, err := ParseFeed([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "n9" || notes[0].Title != "详情" ||
		notes[0].Author != "作者" || notes[0].Likes != 10 {
		t.Fatalf("notes = %+v", notes)
	}
}

func TestParseFeedDisplayTitle(t *testing.T) {
	body := `{"data":{"items":[{"id":"x1","model_type":"note",
      "note_card":{"display_title":"新的标题字段","user":{"nickname":"作者"},
        "interact_info":{"liked_count":7}}}]}}`
	notes, err := ParseFeed([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].Title != "新的标题字段" || notes[0].Author != "作者" || notes[0].Likes != 7 {
		t.Fatalf("notes = %+v", notes)
	}
}

func TestParseCount(t *testing.T) {
	cases := map[any]int{
		"1.2万":     12000,
		"3.4k":     3400,
		"10+":      10,
		"345":      345,
		float64(7): 7,
		"":         0,
		"bad":      0,
	}
	for in, want := range cases {
		if got := parseCount(in); got != want {
			t.Errorf("parseCount(%v) = %d, want %d", in, got, want)
		}
	}
}

func TestParseFeedInvalidJSON(t *testing.T) {
	if _, err := ParseFeed([]byte("not json")); err == nil {
		t.Fatal("invalid JSON must be an error")
	}
}

func TestParseFeedEmpty(t *testing.T) {
	notes, err := ParseFeed([]byte(`{"data":{"items":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Fatalf("notes = %+v", notes)
	}
}

func TestXsecTokenKeptFromItem(t *testing.T) {
	body := `{"items":[{"id":"x1","model_type":"note","xsec_token":"item-token",
      "note_card":{"title":"t","user":{"nickname":"a"}}}]}`
	notes, err := ParseFeed([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].XsecToken != "item-token" ||
		!strings.Contains(notes[0].URL, "xsec_token=item-token") {
		t.Fatalf("notes = %+v", notes)
	}
}
