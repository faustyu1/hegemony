package server

import (
	"encoding/hex"
	"testing"
	"time"
)

func TestSaveSignature(t *testing.T) {
	s := &Server{BotToken: "test-token"}
	save := roomSaveFile{
		Format:     saveFormatV1,
		ExportedAt: time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC),
		Room: roomSaveMeta{
			Name:       "Тестовая партия",
			Visibility: "private",
			Status:     "running",
			MaxPlayers: 8,
		},
		World: &worldSaveData{
			Tick: 5,
			Countries: []savedCountry{
				{ID: 1, Name: "Север", Gold: 60000},
			},
		},
	}
	sig, err := s.computeSaveSignature(save)
	if err != nil {
		t.Fatal(err)
	}
	save.Signature = hex.EncodeToString(sig)

	if !s.verifySaveSignature(save) {
		t.Fatal("expected valid signature to verify")
	}

	// Tamper with 1 unit of gold -> must fail.
	tampered := save
	tampered.World = &worldSaveData{
		Tick: 5,
		Countries: []savedCountry{
			{ID: 1, Name: "Север", Gold: 60001},
		},
	}
	if s.verifySaveSignature(tampered) {
		t.Fatal("expected tampered save to be rejected")
	}

	// Missing signature -> must fail.
	unsigned := save
	unsigned.Signature = ""
	if s.verifySaveSignature(unsigned) {
		t.Fatal("expected unsigned save to be rejected")
	}
}
