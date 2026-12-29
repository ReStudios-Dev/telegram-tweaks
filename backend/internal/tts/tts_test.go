package tts

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tgtweaks/internal/domain"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"Класс 😂👍🏽 до встречи ❤️":  "Класс  до встречи",
		"з+амок и зам+ок":          "за\u0301мок и замо\u0301к",
		"2+2, дом №5, +20°\tтепло": "2+2, дом №5, +20° тепло",
		"а\r\nб":                   "а \nб",
	} {
		if got := clean(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ru_RU-irina-medium.onnx"), nil, 0o600)
	os.WriteFile(filepath.Join(dir, "other.onnx"), nil, 0o600)
	e := &Engine{Python: "sh", Dir: dir}
	const ok = "ru_RU-irina-medium"
	if v := e.Voices(); len(v) != 1 || v[0].Name != "Ирина" {
		t.Fatal(v)
	}
	if _, err := e.Check(ok, strings.Repeat("я", MaxText), 1); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		voice, text string
		speed       float64
		want        string
	}{
		{ok, strings.Repeat("я", MaxText+1), 1, "TEXT_TOO_LONG"},
		{ok, " 😂 … ", 1, "NO_TEXT"},
		{ok, "да", math.NaN(), "BAD_SPEED"},
		{"uk_UA-lada-medium", "да", 1, "NO_VOICE"}, // not installed
		{"other", "да", 1, "NO_VOICE"},
		{"../" + ok, "да", 1, "NO_VOICE"},
	} {
		if _, err := e.Check(c.voice, c.text, c.speed); !domain.IsCode(err, c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestSpeak(t *testing.T) {
	root := "../../data/tts"
	e := &Engine{Python: root + "/venv/bin/python", Dir: root + "/voices"}
	if len(e.Voices()) == 0 {
		t.Skip("run `make voices` first")
	}
	size := func(speed float64) int64 {
		p := filepath.Join(t.TempDir(), "a.wav")
		if err := e.Speak(context.Background(), e.Voices()[0].ID, "Первая строка\n-f вторая строка", speed, p); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return st.Size()
	}
	if slow, fast := size(0.7), size(1.5); fast < 10_000 || slow < fast*3/2 {
		t.Fatal("speed has no effect:", slow, fast)
	}
}
