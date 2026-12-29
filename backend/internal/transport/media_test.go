package transport

import (
	"bytes"
	"io"
	"net/http"
	"os/exec"
	"testing"

	"google.golang.org/protobuf/proto"

	"tgtweaks/internal/pb"
)

func (e env) upload(cookie string, body []byte) (int, []byte) {
	e.Helper()
	r, _ := http.NewRequest("POST", e.url+"/api/media", bytes.NewReader(body))
	r.Header.Set("Cookie", cookie)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		e.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestMediaUploadAndSend(t *testing.T) {
	wav, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=2", "-f", "wav", "-").Output()
	if err != nil {
		t.Skip("ffmpeg is required:", err)
	}
	e := setup(t)
	if code, _ := e.upload("", wav); code != http.StatusUnauthorized {
		t.Fatal("anonymous upload:", code)
	}
	cookie := e.signIn()
	code, b := e.upload(cookie, []byte("not a media file"))
	perr := &pb.Error{}
	if proto.Unmarshal(b, perr); code != http.StatusUnprocessableEntity || perr.Code != "BAD_MEDIA" {
		t.Fatal(code, perr)
	}
	code, b = e.upload(cookie, wav)
	info := &pb.MediaInfo{}
	if err := proto.Unmarshal(b, info); err != nil || code != 200 || info.Kind != pb.MediaInfo_KIND_VOICE || info.DurationSec != 2 {
		t.Fatal(code, info, err)
	}

	get := func(cookie string) int {
		r, _ := http.NewRequest("GET", e.url+"/api/media/"+info.Id, nil)
		r.Header.Set("Cookie", cookie)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if get(cookie) != 200 || get("") != http.StatusUnauthorized {
		t.Fatal("preview access")
	}

	c := e.open(cookie)
	c.push()
	send := func(id string) *pb.ServerEnvelope {
		return c.call(&pb.ClientEnvelope{Payload: &pb.ClientEnvelope_SendMedia{SendMedia: &pb.SendMedia{MediaId: id, ChatIds: []string{"u101", "s207"}}}})
	}
	res := send(info.Id).GetMediaResults().GetResults()
	if len(res) != 2 || res[0].Error != nil || res[1].GetError().GetCode() != "CHAT_FORBIDDEN" {
		t.Fatal(res)
	}
	if got := send("nope").GetError().GetCode(); got != "MEDIA_EXPIRED" {
		t.Fatal(got)
	}
}

func TestSynthesizeAndSend(t *testing.T) {
	e := setup(t)
	c := e.open(e.signIn())
	c.push()
	voices := c.call(&pb.ClientEnvelope{Payload: &pb.ClientEnvelope_ListVoices{ListVoices: &pb.ListVoices{}}}).GetVoiceList().GetVoices()
	if len(voices) == 0 {
		t.Skip("run `make voices` first")
	}
	say := func(voice, text string) *pb.ServerEnvelope {
		return c.call(&pb.ClientEnvelope{Payload: &pb.ClientEnvelope_Synthesize{Synthesize: &pb.Synthesize{VoiceId: voice, Text: text, Speed: 1}}})
	}
	if got := say("nobody", "привет").GetError().GetCode(); got != "NO_VOICE" {
		t.Fatal(got)
	}
	info := say(voices[0].Id, "Привет, это проверка.").GetMediaInfo()
	if info.GetKind() != pb.MediaInfo_KIND_VOICE || info.DurationSec == 0 || len(info.Waveform) != 100 {
		t.Fatal(info)
	}
	res := c.call(&pb.ClientEnvelope{Payload: &pb.ClientEnvelope_SendMedia{SendMedia: &pb.SendMedia{MediaId: info.Id, ChatIds: []string{"u101"}}}})
	if r := res.GetMediaResults().GetResults(); len(r) != 1 || r[0].Error != nil {
		t.Fatal(res)
	}
}
