package e2e

import (
	"encoding/json"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/harness"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestMalformedMessagesCompatibilityAndRequestCorrelation(t *testing.T) {
	s := harness.New(t, "")
	conn, resp, err := websocket.DefaultDialer.Dial(s.Process.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	defer conn.Close()
	requestOn := func(conn *websocket.Conn, payload string, kind int) protocol.Message {
		t.Helper()
		if err := conn.WriteMessage(kind, []byte(payload)); err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			var m protocol.Message
			if err := conn.ReadJSON(&m); err != nil {
				t.Fatal(err)
			}
			if m.Type == "result" {
				return m
			}
		}
	}
	request := func(payload string, kind int) protocol.Message { return requestOn(conn, payload, kind) }
	for _, raw := range []string{`{broken`, `{"id":"1","op":"command","text":"look"}`, `{"id":"2","op":"advanceClock","ms":300000}`, `{"id":"3","op":"login","version":99,"name":"Future"}`} {
		if m := request(raw, websocket.TextMessage); m.OK || m.Error == nil {
			t.Fatal("invalid request accepted", raw, m)
		}
	}
	if m := request(`{"id":"4","op":"create"}`, websocket.BinaryMessage); m.Error == nil || m.Error.Code != "BAD_REQUEST" {
		t.Fatal(m)
	}
	if m := request(`{"id":"5","op":"login","version":1,"name":"Alice","futureField":"ignored"}`, websocket.TextMessage); !m.OK {
		t.Fatal(m)
	}
	created := request(`{"id":"6","op":"create"}`, websocket.TextMessage)
	if !created.OK {
		t.Fatal(created)
	}
	repeated := request(`{"id":"6","op":"create"}`, websocket.TextMessage)
	first, _ := json.Marshal(created)
	again, _ := json.Marshal(repeated)
	if string(first) != string(again) {
		t.Fatal("duplicate request executed again")
	}
	if m := request(`{"id":"6","op":"command","text":"start"}`, websocket.TextMessage); m.Error == nil || m.Error.Code != "ID_REUSED" {
		t.Fatal(m)
	}
	// Unknown actor fields cannot override connection-owned identity or host authority.
	a, invite := party(t, s, "other", 1)
	host := syncClient(t, s, a[0])
	other, resp, err := websocket.DefaultDialer.Dial(s.Process.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	defer other.Close()
	if m := requestOn(other, `{"id":"1","op":"login","version":1,"name":"Passenger"}`, websocket.TextMessage); !m.OK {
		t.Fatal(m)
	}
	if m := requestOn(other, `{"id":"2","op":"join","code":"`+invite+`"}`, websocket.TextMessage); !m.OK {
		t.Fatal(m)
	}
	if m := requestOn(other, `{"id":"3","op":"command","text":"start","playerId":"`+host.PlayerID+`"}`, websocket.TextMessage); m.Error == nil || m.Error.Code != "HOST_ONLY" {
		t.Fatal(m)
	}
	if m := request(`{"id":"7","op":"command","text":"look","playerId":"someone-else","gameCode":"FFFFFFFF"}`, websocket.TextMessage); !m.OK {
		t.Fatal(m)
	}
	if m := request(`{"id":"8","op":"command","text":"`+strings.Repeat("x", 1001)+`"}`, websocket.TextMessage); m.Error == nil || m.Error.Code != "BAD_REQUEST" {
		t.Fatal(m)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(strings.Repeat("x", 9000))); err != nil {
		t.Fatal(err)
	}
	_, _, err = conn.ReadMessage()
	if !websocket.IsCloseError(err, websocket.CloseMessageTooBig) {
		t.Fatalf("oversize frame: %v", err)
	}
}
