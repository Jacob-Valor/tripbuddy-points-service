package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const token = "123456:SECRET-token"

type call struct {
	Method string
	Body   map[string]any
}

// fakeAPI answers each Bot API method with the given JSON response.
func fakeAPI(t *testing.T, responses map[string]string) (*httptest.Server, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, ok := strings.CutPrefix(r.URL.Path, "/bot"+token+"/")
		if !ok || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		calls = append(calls, call{method, body})
		_, _ = io.WriteString(w, responses[method])
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestMethods(t *testing.T) {
	srv, calls := fakeAPI(t, map[string]string{
		"sendMessage":         `{"ok":true,"result":{"message_id":55,"chat":{"id":-100},"text":"hi"}}`,
		"editMessageText":     `{"ok":true,"result":{"message_id":55}}`,
		"answerCallbackQuery": `{"ok":true,"result":true}`,
		"getUpdates": `{"ok":true,"result":[{"update_id":9,"callback_query":{"id":"cb1","from":{"id":1,"username":"noy"},
			"message":{"message_id":55,"chat":{"id":-100}},"data":"ack:3"}},{"update_id":10}]}`,
	})
	c := New(srv.URL+"/", token, nil)
	ctx := context.Background()

	msg, err := c.SendMessage(ctx, SendMessage{ChatID: -100, Text: "hi",
		ReplyParameters: &ReplyParameters{MessageID: 4, AllowSendingWithoutReply: true},
		ReplyMarkup:     &InlineKeyboard{InlineKeyboard: [][]InlineButton{{{Text: "Acknowledge", CallbackData: "ack:3"}}}}})
	if err != nil || msg.MessageID != 55 || msg.Chat.ID != -100 {
		t.Fatalf("SendMessage = %+v, %v", msg, err)
	}
	if err := c.EditMessageText(ctx, -100, 55, "done"); err != nil {
		t.Fatal(err)
	}
	if err := c.AnswerCallbackQuery(ctx, "cb1", "ok"); err != nil {
		t.Fatal(err)
	}
	ups, err := c.GetUpdates(ctx, 9, time.Second)
	if err != nil || len(ups) != 2 || ups[0].CallbackQuery.From.Username != "noy" || ups[0].CallbackQuery.Message.MessageID != 55 ||
		ups[0].CallbackQuery.Data != "ack:3" || ups[1].CallbackQuery != nil {
		t.Fatalf("GetUpdates = %+v, %v", ups, err)
	}

	got, _ := json.Marshal(*calls)
	for _, want := range []string{
		`"Method":"sendMessage"`, `"chat_id":-100`, `"inline_keyboard":[[{"callback_data":"ack:3","text":"Acknowledge"}]]`,
		`"reply_parameters":{"allow_sending_without_reply":true,"message_id":4}`,
		`{"chat_id":-100,"message_id":55,"text":"done"}`, `{"callback_query_id":"cb1","text":"ok"}`,
		`{"allowed_updates":["callback_query"],"offset":9,"timeout":1}`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("requests lack %s:\n%s", want, got)
		}
	}
	// Edit sends no reply_markup, which removes the button.
	if _, ok := (*calls)[1].Body["reply_markup"]; ok {
		t.Error("editMessageText kept a reply_markup")
	}
}

func TestErrorsNeverCarryTheToken(t *testing.T) {
	srv, _ := fakeAPI(t, map[string]string{
		"sendMessage":     `{"ok":false,"error_code":403,"description":"Forbidden: bot was kicked"}`,
		"getUpdates":      `not json`,
		"editMessageText": `{"ok":true,"result":"not a message"}`,
	})
	c := New(srv.URL, token, nil)
	ctx := context.Background()

	_, err := c.SendMessage(ctx, SendMessage{ChatID: 1, Text: "x"})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != 403 || !strings.Contains(err.Error(), "bot was kicked") {
		t.Errorf("API error = %v", err)
	}
	_, err2 := c.GetUpdates(ctx, 0, 0)
	var msg Message
	err3 := c.call(ctx, "editMessageText", map[string]any{}, &msg, time.Second)
	// Transport failure: closed server.
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	_, err4 := New(dead.URL, token, nil).SendMessage(ctx, SendMessage{})
	_, err5 := New("://bad", token, nil).SendMessage(ctx, SendMessage{})
	err6 := c.call(ctx, "x", map[string]any{"bad": func() {}}, nil, time.Second)
	for i, err := range []error{err, err2, err3, err4, err5, err6} {
		if err == nil {
			t.Errorf("error %d is nil", i)
			continue
		}
		if strings.Contains(err.Error(), "SECRET") {
			t.Errorf("error %d leaks the token: %v", i, err)
		}
	}
}

func TestDefaultClientVerifiesTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
	}))
	defer srv.Close()
	if err := New(srv.URL, token, nil).AnswerCallbackQuery(context.Background(), "x", ""); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("self-signed certificate accepted: %v", err)
	}
	if err := New(srv.URL, token, srv.Client()).AnswerCallbackQuery(context.Background(), "x", ""); err != nil {
		t.Fatalf("trusted certificate: %v", err)
	}
}
