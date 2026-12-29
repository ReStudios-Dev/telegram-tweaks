// Package tts turns text into speech with Piper, a neural engine that runs
// locally: message texts never leave the server.
package tts

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"tgtweaks/internal/domain"
)

const (
	MaxText  = 2000 // characters, about two and a half minutes
	minSpeed = 0.7
	maxSpeed = 1.5
)

type Engine struct {
	Python string // interpreter that has piper-tts installed
	Dir    string // folder with *.onnx voices
}

func (e *Engine) model(id string) string { return filepath.Join(e.Dir, id+".onnx") }

// Voices returns only what is installed, so the list never offers a dead option.
func (e *Engine) Voices() []Voice {
	if _, err := exec.LookPath(e.Python); err != nil {
		return nil
	}
	var out []Voice
	for _, v := range catalog {
		if _, err := os.Stat(e.model(v.ID)); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// Check validates a request before any heavy work and returns the text to speak.
func (e *Engine) Check(voice, text string, speed float64) (string, error) {
	if utf8.RuneCountInString(text) > MaxText {
		return "", domain.NewError("TEXT_TOO_LONG")
	}
	if !(speed >= minSpeed && speed <= maxSpeed) { // also rejects NaN
		return "", domain.NewError("BAD_SPEED")
	}
	if text = clean(text); !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return "", domain.NewError("NO_TEXT")
	}
	// The id becomes a file name: only ids from the catalog may pass.
	for _, v := range e.Voices() {
		if v.ID == voice {
			return text, nil
		}
	}
	return "", domain.NewError("NO_VOICE")
}

// Speak writes a WAV file. The arguments must have passed Check.
func (e *Engine) Speak(ctx context.Context, voice, text string, speed float64, path string) error {
	cmd := exec.CommandContext(ctx, e.Python, "-m", "piper_tts", "-m", e.model(voice), "-f", path,
		"--length-scale", strconv.FormatFloat(1/speed, 'f', 3, 64), "--sentence-silence", "0.25")
	cmd.Stdin = strings.NewReader(text + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("piper: %w: %s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	return nil
}

var stress = regexp.MustCompile(`\+([аеёиоуыэюяіїєАЕЁИОУЫЭЮЯІЇЄ])`)

// clean drops emoji, which the engine would read out by name, and turns the
// easy to type "з+амок" into a real stress mark.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case unicode.IsSpace(r):
			return ' '
		case r >= 0x2190 && unicode.Is(unicode.So, r), r >= 0x1F000 && r <= 0x1FAFF,
			r == 0xFE0F, r == 0x200D, r == 0x20E3, unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(stress.ReplaceAllString(s, "$1\u0301"))
}
