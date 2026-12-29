package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tgtweaks/internal/domain"
)

func generate(t *testing.T, name string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required")
	}
	p := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("ffmpeg", append(append([]string{"-v", "error"}, args...), p)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return p
}

func streams(t *testing.T, path string) string {
	t.Helper()
	b, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,width,height,channels,pix_fmt:format_tags", "-of", "compact", path).CombinedOutput()
	if err != nil {
		t.Fatal(string(b))
	}
	return string(b)
}

func TestMusicWithCoverBecomesVoice(t *testing.T) {
	t.Parallel()
	sound := generate(t, "s.mp3", "-f", "lavfi", "-i", "sine=d=3")
	cover := generate(t, "c.jpg", "-f", "lavfi", "-i", "color=red:s=200x200", "-frames:v", "1")
	src := generate(t, "a.mp3", "-i", sound, "-i", cover, "-map", "0", "-map", "1", "-c", "copy", "-disposition:v", "attached_pic", "-metadata", "title=secret")
	m, cut, err := convert(context.Background(), src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != domain.MediaVoice || cut || len(m.Waveform) != bars || (m.Duration-3*time.Second).Abs() > 200*time.Millisecond {
		t.Fatalf("%+v %v", m, cut)
	}
	if s := streams(t, m.Path); !strings.Contains(s, "opus") || !strings.Contains(s, "channels=1") || strings.Contains(s, "secret") {
		t.Fatal(s)
	}
}

func TestVideoBecomesRound(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"wide with sound": {"-f", "lavfi", "-i", "testsrc=s=640x360:r=10:d=2", "-f", "lavfi", "-i", "sine=d=2"},
		"tall and silent": {"-f", "lavfi", "-i", "testsrc=s=202x360:r=10:d=2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, cut, err := convert(context.Background(), generate(t, "v.mp4", args...), t.TempDir())
			if err != nil || m.Kind != domain.MediaRound || cut || m.Duration < time.Second {
				t.Fatalf("%+v %v %v", m, cut, err)
			}
			if s := streams(t, m.Path); !strings.Contains(s, "h264|width=384|height=384|pix_fmt=yuv420p") {
				t.Fatal(s)
			}
			if st, err := os.Stat(m.ThumbPath); err != nil || st.Size() == 0 {
				t.Fatal("no thumbnail", err)
			}
		})
	}
}

func TestLongVideoIsCutToAMinute(t *testing.T) {
	t.Parallel()
	m, cut, err := convert(context.Background(), generate(t, "v.mp4", "-f", "lavfi", "-i", "color=blue:s=64x64:r=2:d=70"), t.TempDir())
	if err != nil || !cut || m.Duration > maxRound || m.Duration < 59*time.Second {
		t.Fatalf("%+v %v %v", m, cut, err)
	}
}

// A playlist could make ffmpeg read any file on the server.
func TestPlaylistsAreRefused(t *testing.T) {
	t.Parallel()
	target := generate(t, "private.wav", "-f", "lavfi", "-i", "sine=d=1")
	for _, body := range []string{
		"#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nfile://" + target + "\n#EXT-X-ENDLIST\n",
		"ffconcat version 1.0\nfile '" + target + "'\n",
	} {
		src := filepath.Join(t.TempDir(), "source")
		os.WriteFile(src, []byte(body), 0o600)
		if m, _, err := convert(context.Background(), src, t.TempDir()); !domain.IsCode(err, "BAD_MEDIA") {
			t.Fatalf("%+v %v", m, err)
		}
	}
}

func TestDropKeepsNewestOfTheAccount(t *testing.T) {
	s := &Service{}
	for i, acc := range []int64{1, 2, 1, 1, 1} {
		s.items = append(s.items, &Item{ID: string(rune('a' + i)), account: acc, dir: filepath.Join(t.TempDir(), "x")})
	}
	n := 0
	s.drop(func(x *Item) bool {
		if x.account == 1 {
			n++
		}
		return x.account == 1 && n > perAccount
	})
	got := ""
	for _, x := range s.items {
		got += x.ID
	}
	if got != "bcde" {
		t.Fatal(got)
	}
	if _, err := s.Get(2, "c"); err == nil {
		t.Fatal("another account's file is visible")
	}
}
