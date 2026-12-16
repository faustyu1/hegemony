package server

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type AdminConfig struct {
	Mode       string
	TelegramID int64
	BotID      int64
	BackupDir  string
}

// https://core.telegram.org/bots/webapps#validating-data-for-third-party-use
const telegramPublicKey = "e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d"

func (a AdminConfig) actor(raw string) string {
	if a.Mode == "local" {
		return "local"
	}
	key, _ := hex.DecodeString(telegramPublicKey)
	if a.Mode == "telegram" && a.verify(raw, key, time.Now()) {
		return "tg:" + strconv.FormatInt(a.TelegramID, 10)
	}
	return ""
}

func (a AdminConfig) verify(raw string, key ed25519.PublicKey, now time.Time) bool {
	if a.BotID <= 0 || a.TelegramID <= 0 || len(raw) > 16384 {
		return false
	}
	fields, err := url.ParseQuery(raw)
	if err != nil {
		return false
	}
	var lines []string
	for k, v := range fields {
		if len(v) != 1 || strings.ContainsAny(k, "\r\n=") || strings.ContainsAny(v[0], "\r\n") {
			return false
		}
		if k != "hash" && k != "signature" {
			lines = append(lines, k+"="+v[0])
		}
	}
	sort.Strings(lines)
	sig, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(fields.Get("signature"), "="))
	msg := strconv.FormatInt(a.BotID, 10) + ":WebAppData\n" + strings.Join(lines, "\n")
	if err != nil || !ed25519.Verify(key, []byte(msg), sig) {
		return false
	}
	date, err := strconv.ParseInt(fields.Get("auth_date"), 10, 64)
	if err != nil || date > now.Unix()+30 || date < now.Unix()-900 {
		return false
	}
	var user struct {
		ID int64 `json:"id"`
	}
	return json.Unmarshal([]byte(fields.Get("user")), &user) == nil && user.ID == a.TelegramID
}
