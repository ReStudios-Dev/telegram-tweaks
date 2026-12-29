package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr       string
	DBPath     string
	WebDir     string
	TTSDir     string // Piper voices
	TTSPython  string // interpreter with piper-tts
	Demo       bool
	APIID      int
	APIHash    string
	Secret     []byte   // 32 bytes, encrypts Telegram sessions at rest
	Origins    []string // extra allowed origins, e.g. the Vite dev server
	Secure     bool     // mark cookies Secure (HTTPS)
	TrustProxy bool     // take client IP from X-Forwarded-For
}

func Load() (Config, error) {
	c := Config{
		Addr:       env("ADDR", "127.0.0.1:8080"),
		DBPath:     env("DB_PATH", "data/tgtweaks.db"),
		WebDir:     env("WEB_DIR", "../web/dist"),
		TTSDir:     env("TTS_DIR", "data/tts/voices"),
		TTSPython:  env("TTS_PYTHON", "data/tts/venv/bin/python"),
		Demo:       flag("DEMO"),
		APIHash:    os.Getenv("TG_API_HASH"),
		Secure:     flag("COOKIE_SECURE"),
		TrustProxy: flag("TRUST_PROXY"),
	}
	for _, o := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.Origins = append(c.Origins, o)
		}
	}
	if c.Demo {
		// Demo never touches real data: the database lives in memory.
		c.DBPath = ":memory:"
		c.Secret = make([]byte, 32)
		return c, nil
	}
	var err error
	if c.APIID, err = strconv.Atoi(os.Getenv("TG_API_ID")); err != nil || c.APIHash == "" {
		return c, errors.New("TG_API_ID and TG_API_HASH are required (get them at https://my.telegram.org), or set DEMO=1")
	}
	if c.Secret, err = base64.StdEncoding.DecodeString(os.Getenv("APP_SECRET")); err != nil || len(c.Secret) != 32 {
		return c, fmt.Errorf("APP_SECRET must be 32 bytes in base64: openssl rand -base64 32")
	}
	return c, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func flag(k string) bool { v, _ := strconv.ParseBool(os.Getenv(k)); return v }
