package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"tgtweaks/internal/domain"
)

const (
	maxRound = time.Minute // Telegram's own limit for round videos
	maxVoice = time.Hour
	side     = 384
	bars     = 100
)

// Uploaded files are untrusted. The whitelists keep ffmpeg away from playlist
// formats, which could make it read other local files or open URLs.
var untrusted = []string{
	"-protocol_whitelist", "file",
	"-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,mp3,ogg,wav,w64,flac,aac,ac3,amr,avi,asf,mpeg,mpegts,caf,aiff,flv",
	"-max_pixels", "40000000",
}

type probe struct {
	Streams []struct {
		Index       int    `json:"index"`
		Type        string `json:"codec_type"`
		Disposition struct {
			Cover int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func inspect(ctx context.Context, path string) (probe, error) {
	args := append([]string{"-v", "error"}, untrusted...)
	out, err := run(ctx, "ffprobe", append(args, "-show_streams", "-show_format", "-of", "json", "-i", path)...)
	var p probe
	if err == nil {
		err = json.Unmarshal(out, &p)
	}
	return p, err
}

func (p probe) length() time.Duration {
	s, _ := strconv.ParseFloat(p.Format.Duration, 64)
	return time.Duration(s * float64(time.Second))
}

// convert picks the result by content: real video becomes a round message, sound
// becomes a voice one. Cover art inside a music file doesn't count as video.
func convert(ctx context.Context, src, dir string) (m domain.Media, truncated bool, err error) {
	bad := func(err error) (domain.Media, bool, error) {
		if errors.Is(err, exec.ErrNotFound) {
			return m, false, &domain.Error{Code: "NO_FFMPEG", Cause: err}
		}
		if ctx.Err() != nil {
			return m, false, &domain.Error{Code: "CONVERT_TIMEOUT", Cause: ctx.Err()}
		}
		return m, false, &domain.Error{Code: "BAD_MEDIA", Cause: err}
	}
	p, err := inspect(ctx, src)
	if err != nil {
		return bad(err)
	}
	video, audio := -1, -1
	for _, s := range p.Streams {
		switch {
		case s.Type == "video" && s.Disposition.Cover == 0 && video < 0:
			video = s.Index
		case s.Type == "audio" && audio < 0:
			audio = s.Index
		}
	}
	// -map_metadata -1 drops titles, camera model and GPS position.
	in := append(append([]string{"-v", "error", "-nostdin", "-y"}, untrusted...), "-i", src, "-map_metadata", "-1", "-map_chapters", "-1")
	switch {
	case video >= 0:
		m = domain.Media{Kind: domain.MediaRound, Side: side, Path: filepath.Join(dir, "round.mp4"), ThumbPath: filepath.Join(dir, "thumb.jpg")}
		args := append(in, "-map", fmt.Sprintf("0:%d", video))
		if audio >= 0 {
			args = append(args, "-map", fmt.Sprintf("0:%d", audio), "-c:a", "aac", "-b:a", "64k", "-ac", "1", "-ar", "48000")
		}
		args = append(args, "-t", seconds(maxRound),
			"-vf", fmt.Sprintf("crop='min(iw,ih)':'min(iw,ih)',scale=%d:%d,setsar=1,fps=30", side, side),
			"-c:v", "libx264", "-preset", "veryfast", "-crf", "24", "-maxrate", "1200k", "-bufsize", "2400k",
			"-pix_fmt", "yuv420p", "-movflags", "+faststart", m.Path)
		if _, err := run(ctx, "ffmpeg", args...); err != nil {
			return bad(err)
		}
		if _, err := run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-y", "-i", m.Path, "-frames:v", "1", "-vf", "scale=320:320", m.ThumbPath); err != nil {
			return bad(err)
		}
		done, err := inspect(ctx, m.Path)
		if err != nil {
			return bad(err)
		}
		m.Duration = min(done.length(), maxRound)
		truncated = p.length() > maxRound+time.Second/2
	case audio >= 0:
		m = domain.Media{Kind: domain.MediaVoice, Path: filepath.Join(dir, "voice.ogg")}
		args := append(in, "-map", fmt.Sprintf("0:%d", audio), "-t", seconds(maxVoice),
			"-c:a", "libopus", "-b:a", "48k", "-ac", "1", "-ar", "48000", m.Path)
		if _, err := run(ctx, "ffmpeg", args...); err != nil {
			return bad(err)
		}
		if m.Waveform, m.Duration, err = waveform(ctx, m.Path); err != nil {
			return bad(err)
		}
		truncated = p.length() > maxVoice+time.Second/2
	default:
		return bad(errors.New("no audio or video stream"))
	}
	if m.Duration <= 0 {
		return bad(errors.New("empty result"))
	}
	return m, truncated, nil
}

func seconds(d time.Duration) string { return strconv.Itoa(int(d / time.Second)) }

// waveform measures the loudness shape shown inside a voice message, and the
// exact length while at it.
func waveform(ctx context.Context, path string) ([]byte, time.Duration, error) {
	const rate, block = 8000, 80 // 10 ms per block
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-i", path, "-f", "s16le", "-ac", "1", "-ar", strconv.Itoa(rate), "-")
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, err
	}
	if err := cmd.Start(); err != nil {
		return nil, 0, err
	}
	r := bufio.NewReaderSize(out, 64<<10)
	var peaks []int
	samples := 0
	buf := make([]byte, block*2)
	for {
		n, err := io.ReadFull(r, buf)
		peak := 0
		for i := 0; i+1 < n; i += 2 {
			v := int(int16(binary.LittleEndian.Uint16(buf[i:])))
			peak = max(peak, v, -v)
		}
		if n > 1 {
			samples += n / 2
			peaks = append(peaks, peak)
		}
		if err != nil {
			break // end of stream; a real failure shows up in Wait
		}
	}
	if err := cmd.Wait(); err != nil {
		return nil, 0, fmt.Errorf("%w: %s", err, stderr.Bytes())
	}
	return levels(peaks), time.Duration(samples) * time.Second / rate, nil
}

// levels squeezes peaks into 100 bars, relative to the loudest one.
func levels(peaks []int) []byte {
	out := make([]byte, bars)
	if len(peaks) == 0 {
		return out
	}
	sums := make([]int, bars)
	top := 1
	for i := range out {
		from := i * len(peaks) / bars
		to := max(from+1, (i+1)*len(peaks)/bars)
		for _, p := range peaks[from:to] {
			sums[i] += p
		}
		sums[i] /= to - from
		top = max(top, sums[i])
	}
	for i, s := range sums {
		out[i] = byte(s * 31 / top)
	}
	return out
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}
