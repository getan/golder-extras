package xcli

import (
	"strings"
	"testing"
)

const timelineFixture = `{
  "data": {
    "home": {
      "home_timeline_instruction": {
        "entries": [
          {
            "entryId": "tweet-1",
            "content": {
              "itemContent": {
                "tweet_results": {
                  "result": {
                    "__typename": "Tweet",
                    "rest_id": "1",
                    "legacy": {
                      "full_text": "short &amp; text",
                      "created_at": "Wed Dec 17 00:00:00 +0000 2025",
                      "reply_count": 2,
                      "retweet_count": 3,
                      "favorite_count": 4,
                      "quote_count": 5
                    },
                    "core": {
                      "user_results": {
                        "result": {
                          "core": {"name": "Alice", "screen_name": "alice"}
                        }
                      }
                    },
                    "views": {"count": "1000"},
                    "note_tweet": {
                      "note_tweet_results": {
                        "result": {"text": "long hello &amp; goodbye"}
                      }
                    }
                  }
                }
              }
            }
          },
          {
            "entryId": "promoted-1",
            "content": {
              "itemContent": {
                "tweet_results": {
                  "result": {
                    "__typename": "Tweet",
                    "rest_id": "promo",
                    "legacy": {"full_text": "ad"}
                  }
                }
              }
            }
          },
          {
            "entryId": "cursor-bottom",
            "content": {"value": "cursor"}
          },
          {
            "entryId": "tweet-2",
            "content": {
              "itemContent": {
                "tweet_results": {
                  "result": {
                    "__typename": "TweetWithVisibilityResults",
                    "tweet": {
                      "rest_id": "2",
                      "legacy": {
                        "full_text": "wrapped",
                        "created_at": "Wed Dec 17 00:01:00 +0000 2025",
                        "extended_entities": {
                          "media": [
                            {"type": "photo", "media_url_https": "https://pbs.twimg.com/a.jpg"}
                          ]
                        }
                      },
                      "core": {
                        "user_results": {
                          "result": {
                            "legacy": {"name": "Bob", "screen_name": "bob"}
                          }
                        }
                      }
                    }
                  }
                }
              }
            }
          },
          {
            "entryId": "tweet-1",
            "content": {
              "itemContent": {
                "tweet_results": {
                  "result": {
                    "__typename": "Tweet",
                    "rest_id": "1",
                    "legacy": {"full_text": "duplicate"}
                  }
                }
              }
            }
          }
        ]
      }
    }
  }
}`

func TestParseTimeline(t *testing.T) {
	posts, err := ParseTimeline([]byte(timelineFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 {
		t.Fatalf("got %d posts, want 2: %+v", len(posts), posts)
	}
	first := posts[0]
	if first.ID != "1" || first.Author != "Alice" || first.Handle != "alice" {
		t.Fatalf("first post = %+v", first)
	}
	if first.Text != "long hello & goodbye" {
		t.Fatalf("note text = %q", first.Text)
	}
	if first.Views != 1000 || first.Reposts != 3 || first.Likes != 4 {
		t.Fatalf("stats = %+v", first)
	}
	if first.CreatedAt.Year() != 2025 {
		t.Fatalf("created_at = %v", first.CreatedAt)
	}
	if !strings.HasSuffix(first.URL, "/alice/status/1") {
		t.Fatalf("url = %q", first.URL)
	}
	second := posts[1]
	if second.ID != "2" || second.Author != "Bob" || second.Handle != "bob" {
		t.Fatalf("second post = %+v", second)
	}
	if len(second.Media) != 1 || second.Media[0].Type != "photo" ||
		second.Media[0].URL != "https://pbs.twimg.com/a.jpg" {
		t.Fatalf("media = %+v", second.Media)
	}
}

func TestParseTimelineRetweet(t *testing.T) {
	body := `{"entries":[{"entryId":"tweet-9","content":{"itemContent":{"tweet_results":{"result":{
      "__typename":"Tweet","rest_id":"9","legacy":{
        "full_text":"RT text",
        "created_at":"Wed Dec 17 00:02:00 +0000 2025",
        "retweeted_status_result":{"result":{
          "__typename":"Tweet","rest_id":"10","legacy":{"full_text":"original","created_at":"Wed Dec 17 00:01:00 +0000 2025"},
          "core":{"user_results":{"result":{"core":{"name":"Orig","screen_name":"orig"}}}}
        }}
      },
      "core":{"user_results":{"result":{"core":{"name":"Retweeter","screen_name":"rt"}}}}
    }}}}}]}`
	posts, err := ParseTimeline([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 1 {
		t.Fatalf("got %d posts, want 1", len(posts))
	}
	post := posts[0]
	if post.ID != "10" || post.Author != "Orig" || post.Handle != "orig" {
		t.Fatalf("original post = %+v", post)
	}
	if !post.Repost || post.RepostedBy != "rt" {
		t.Fatalf("retweet markers = %+v", post)
	}
}

func TestParseTimelineInvalidJSON(t *testing.T) {
	if _, err := ParseTimeline([]byte("not json")); err == nil {
		t.Fatal("invalid JSON must be an error")
	}
}
