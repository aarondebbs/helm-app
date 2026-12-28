package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// chatState is what the chat window shows: the conversation plus whether the PC is connected.
type chatState struct {
	Messages []chatLine `json:"messages"`
	Typing   bool       `json:"typing"` // support is writing
	Typer    string     `json:"typer"`  // the name of who is
	Online   bool       `json:"online"`
	Enabled  bool       `json:"enabled"`
	Org      string     `json:"org"`
	Accent   string     `json:"accent"`
	Logo     bool       `json:"logo"`
	MaxFile  int64      `json:"maxFile"` // 0: no files
	Note     string     `json:"note"`    // about the encryption, shown above the conversation
}

var chatHTTP = &http.Client{Timeout: 4 * time.Second}

func chatBase(s TrayStatus) (string, error) {
	if s.Control == "" || s.ChatToken == "" {
		return "", errors.New("the Helm agent is not ready yet")
	}
	return "http://" + s.Control + "/chat/" + s.ChatToken, nil
}

// chatURL is the address of the chat page served by the agent on this PC.
func chatURL(s TrayStatus) string {
	b, err := chatBase(s)
	if err != nil {
		return ""
	}
	return b + "/"
}

// chatFetch asks the local agent for the conversation. Reading it also clears the "unread" count, unless the window is
// in the background (peek).
func chatFetch(s TrayStatus, peek bool) (chatState, error) {
	var st chatState
	b, err := chatBase(s)
	if err != nil {
		return st, err
	}
	if b += "/m"; peek {
		b += "?peek=1"
	}
	resp, err := chatHTTP.Get(b)
	if err != nil {
		return st, errors.New("could not reach the Helm agent on this PC")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return st, errors.New("the Helm agent refused the request")
	}
	return st, json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&st)
}

// typing says who is writing, or "" when nobody is.
func (s chatState) typing() string {
	switch {
	case !s.Typing || !s.Online || !s.Enabled:
		return ""
	case s.Typer != "":
		return s.Typer + " is typing…"
	}
	return "Support is typing…"
}

// chatTellTyping lets support see that somebody here is writing.
func chatTellTyping(s TrayStatus) {
	b, err := chatBase(s)
	if err != nil {
		return
	}
	req, _ := http.NewRequest("POST", b+"/typing", nil)
	req.Header.Set("X-Helm-Chat", "1")
	if resp, err := chatHTTP.Do(req); err == nil {
		resp.Body.Close()
	}
}

// chatPost sends one message from the person at this PC.
func chatPost(s TrayStatus, text string) error {
	b, err := chatBase(s)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"text": text})
	req, _ := http.NewRequest("POST", b+"/send", bytes.NewReader(body))
	req.Header.Set("X-Helm-Chat", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := chatHTTP.Do(req)
	if err != nil {
		return errors.New("could not reach the Helm agent on this PC")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusTooManyRequests:
		return errors.New("you are sending messages too fast")
	case http.StatusServiceUnavailable:
		return errors.New("this PC is not connected right now")
	}
	return errors.New("the message could not be sent")
}

// chatFileHTTP waits longer: the agent may have to pass the file on over a slow connection.
var chatFileHTTP = &http.Client{Timeout: 11 * time.Minute}

// chatGet reads a file of the conversation ("file/<id>") or the logo ("logo") from the local agent.
func chatGet(s TrayStatus, what string, limit int64) ([]byte, error) {
	b, err := chatBase(s)
	if err != nil {
		return nil, err
	}
	resp, err := chatFileHTTP.Get(b + "/" + what)
	if err != nil {
		return nil, errors.New("could not reach the Helm agent on this PC")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, errors.New(strings.TrimSpace(string(t)))
	}
	d, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(d)) > limit || resp.ContentLength >= 0 && int64(len(d)) != resp.ContentLength {
		return nil, errors.New("the file could not be fetched; try again")
	}
	return d, nil
}

// chatPostFile sends one file, with an optional line of text below it.
func chatPostFile(s TrayStatus, name, text string, data []byte) error {
	b, err := chatBase(s)
	if err != nil {
		return err
	}
	req, _ := http.NewRequest("POST", b+"/file?"+url.Values{"name": {name}, "text": {text}}.Encode(), bytes.NewReader(data))
	req.Header.Set("X-Helm-Chat", "1")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := chatFileHTTP.Do(req)
	if err != nil {
		return errors.New("could not reach the Helm agent on this PC")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	t, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	if m := strings.TrimSpace(string(t)); m != "" {
		return errors.New(m)
	}
	return errors.New("the file could not be sent")
}

// readTrayStatus loads the status file the service keeps up to date.
func readTrayStatus() (TrayStatus, error) {
	var s TrayStatus
	b, err := os.ReadFile(statusPath())
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}
