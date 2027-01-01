package bambu

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/bambu/bambutest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

// connected is a connection to a printer that has said the given state.
func connected(t *testing.T, fake *bambutest.Printer, state string) *Printer {
	t.Helper()
	fake.Report = `{"print":{"gcode_state":"` + state + `"}}`
	p := Connect(addressOf(fake))
	t.Cleanup(p.Close)
	until(t, "the status arrives", func() bool { return p.Status().State == states[state] })
	return p
}

func TestTheCardListsOnlyFilesToPrint(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	fake.Put("/Little dragon.gcode.3mf", "12345")
	fake.Put("/cache/vase.3mf", "1")
	fake.Put("/video.avi", "1")

	files, err := connected(t, fake, "IDLE").Stored(t.Context())

	want := map[string]int64{"/Little dragon.gcode.3mf": 5, "/cache/vase.3mf": 1}
	got := map[string]int64{}
	for _, f := range files {
		got[f.Path] = f.Size
	}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("Stored = %v and %v, want %v", got, err, want)
	}
}

func TestFilesGoToTheCardAndBack(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := connected(t, fake, "IDLE")
	content := strings.Repeat("a long file ", 50_000)

	at, err := p.Send(t.Context(), "vase.gcode.3mf", strings.NewReader(content))
	if err != nil || at != "/vase.gcode.3mf" || fake.Files()[at] != content {
		t.Fatalf("Send = %q and %v, want the file on the card", at, err)
	}
	var back strings.Builder
	if err := p.Fetch(t.Context(), at, &back); err != nil || back.String() != content {
		t.Errorf("Fetch gives %d bytes and %v, want the %d bytes of the file", back.Len(), err, len(content))
	}

	fake.Put("/other.3mf", "1")
	if err := p.Delete(t.Context(), at); err != nil || len(fake.Files()) != 1 {
		t.Errorf("Delete gives %v and leaves %d files, want only the other one", err, len(fake.Files()))
	}
	if err := p.Delete(t.Context(), at); !errors.Is(err, printer.ErrStorage) {
		t.Errorf("Delete gives %v the second time, want %v", err, printer.ErrStorage)
	}
}

func TestTheCardSaysWhatIsWrong(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := connected(t, fake, "IDLE")
	wrongCode := &Printer{address: addressOf(fake), card: make(chan struct{}, 1)}
	wrongCode.address.AccessCode = "00000000"

	if _, err := wrongCode.Stored(t.Context()); !errors.Is(err, printer.ErrAccess) {
		t.Errorf("a wrong access code gives %v, want %v", err, printer.ErrAccess)
	}
	if err := p.Fetch(t.Context(), "/gone.3mf", &strings.Builder{}); !errors.Is(err, printer.ErrStorage) {
		t.Errorf("a missing file gives %v, want %v", err, printer.ErrStorage)
	}
	for _, name := range []string{"", "/", "/config.json", "/other/a.3mf", "/../a.3mf", "/cache/../a.3mf", "a.3mf", "/a\r\nDELE b.3mf"} {
		if err := p.Fetch(t.Context(), name, &strings.Builder{}); !errors.Is(err, printer.ErrNoStored) {
			t.Errorf("the path %q gives %v, want %v", name, err, printer.ErrNoStored)
		}
		if err := p.Delete(t.Context(), name); !errors.Is(err, printer.ErrNoStored) {
			t.Errorf("deleting the path %q gives %v, want %v", name, err, printer.ErrNoStored)
		}
		if err := p.Start(t.Context(), printer.Job{Path: name, Plate: 1}); !errors.Is(err, printer.ErrNoStored) {
			t.Errorf("a print of the path %q gives %v, want %v", name, err, printer.ErrNoStored)
		}
	}
}

func TestAStartedPrintShowsAtOnce(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := connected(t, fake, "FINISH")

	if err := p.Start(t.Context(), printer.Job{Path: "/cache/vase.gcode.3mf", Name: "Vase", Plate: 2}); err != nil {
		t.Fatal(err)
	}

	sent := fake.Requests()[1]
	for _, part := range []string{
		`"command":"project_file"`, `"param":"Metadata/plate_2.gcode"`, `"url":"file:///sdcard/cache/vase.gcode.3mf"`,
		`"subtask_name":"Vase"`, `"use_ams":false`,
	} {
		if !strings.Contains(sent, part) {
			t.Errorf("the printer got %s, want %s in it", sent, part)
		}
	}
	if got := p.Status().State; got != printer.Preparing {
		t.Errorf("the state is %q right after the start, want %q", got, printer.Preparing)
	}
	p.hear([]byte(`{"print":{"gcode_state":"RUNNING"}}`))
	p.hear([]byte(`{"print":{"gcode_state":"FAILED"}}`))
	if got := p.Status().State; got != printer.Failed {
		t.Errorf("the state is %q after the print ended, want %q", got, printer.Failed)
	}
}

func TestPauseResumeAndStop(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := connected(t, fake, "RUNNING")

	err := errors.Join(p.Pause(t.Context()), p.Resume(t.Context()), p.Stop(t.Context()))

	var got []string
	for _, r := range fake.Requests()[1:] {
		for _, command := range []string{"pause", "resume", "stop"} {
			if strings.Contains(r, `"command":"`+command+`"`) {
				got = append(got, command)
			}
		}
	}
	if want := []string{"pause", "resume", "stop"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("the printer got %q and the error is %v, want %q", got, err, want)
	}
}

func TestACommandSaysWhyItFailed(t *testing.T) {
	for said, want := range map[string]error{
		`{"print":{"sequence_id":"SEQUENCE","result":"fail","reason":"busy"}}`:                         printer.ErrRefused,
		`{"print":{"sequence_id":"SEQUENCE","result":"failed","reason":"mqtt message verify failed"}}`: printer.ErrDeveloper,
	} {
		fake := bambutest.Start(t, bambutest.Serial)
		fake.Answer = said
		if err := connected(t, fake, "RUNNING").Pause(t.Context()); !errors.Is(err, want) {
			t.Errorf("%s gives %v, want %v", said, err, want)
		}
	}
	if err := Connect(Address{Host: "127.0.0.1", MQTTPort: 1}).Stop(t.Context()); !errors.Is(err, printer.ErrUnreachable) {
		t.Errorf("a printer that is away gives %v, want %v", err, printer.ErrUnreachable)
	}
}

func TestTheAnswerToAnotherProgramDoesNotCount(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	fake.Answer = `{"print":{"sequence_id":"1","result":"success"}}`
	p := connected(t, fake, "RUNNING")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	if err := p.Pause(ctx); !errors.Is(err, printer.ErrNoAnswer) {
		t.Errorf("Pause gives %v, want %v", err, printer.ErrNoAnswer)
	}
}

func TestAPrintThatNeverShowsIsForgotten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &Printer{report: report{}, started: time.Now()}
		p.hear([]byte(`{"print":{"gcode_state":"IDLE"}}`))
		if got := p.current().State; got != printer.Preparing {
			t.Errorf("the state is %q, want %q", got, printer.Preparing)
		}
		time.Sleep(startTimeout)
		if got := p.current().State; got != printer.Idle {
			t.Errorf("the state is %q later, want %q", got, printer.Idle)
		}
	})
}

func TestSkippingNamesAllPieces(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := connected(t, fake, "RUNNING")

	err := p.Skip(t.Context(), []int{7, 300})

	if sent := fake.Requests()[1]; err != nil || !strings.Contains(sent, `"command":"skip_objects"`) || !strings.Contains(sent, `"obj_list":[7,300]`) {
		t.Errorf("the printer got %s and the error is %v, want both pieces", sent, err)
	}
	p.hear([]byte(`{"print":{"s_obj":[7,300]}}`))
	if got := p.Status().Skipped; !slices.Equal(got, []int{7, 300}) {
		t.Errorf("the status names %v, want the skipped pieces", got)
	}
}

func TestAPrintIsMineUntilItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		begun := func() *Printer { return &Printer{report: report{}, started: time.Now(), job: "Vase"} }
		say := func(p *Printer, state, job string) {
			p.hear([]byte(`{"print":{"gcode_state":"` + state + `","subtask_name":"` + job + `"}}`))
		}
		want := func(p *Printer, what string, mine bool) {
			if p.Mine() != mine {
				t.Errorf("%s: Mine is %v, want %v", what, !mine, mine)
			}
		}
		p := begun()
		say(p, "FINISH", "Vase")
		want(p, "the end of the print before", false)
		say(p, "PREPARE", "Vase")
		say(p, "PAUSE", "Vase")
		want(p, "the paused print", true)
		say(p, "RUNNING", "Dragon")
		want(p, "a print with another name", false)
		say(p, "RUNNING", "Vase")
		say(p, "FINISH", "Vase")
		say(p, "RUNNING", "Vase")
		want(p, "the same print again from elsewhere", false)

		p = begun()
		time.Sleep(startTimeout + time.Second)
		say(p, "RUNNING", "Vase")
		want(p, "a print that shows up too late", false)
	})
}

func TestTheStatusNamesTheFileThatPrints(t *testing.T) {
	for said, want := range map[string]printer.Status{
		`"gcode_file":"vase.gcode.3mf","subtask_name":""`:                                {File: "vase.gcode.3mf", Job: "vase"},
		`"gcode_file":"vase.gcode.3mf","subtask_name":"Vase","plate_idx":2`:              {File: "vase.gcode.3mf", Job: "Vase", Plate: 2},
		`"gcode_file":"/data/Metadata/plate_3.gcode","subtask_name":"A","plate_idx":"1"`: {Job: "A", Plate: 3},
		`"gcode_file":"","subtask_name":"A","plate_idx":0`:                               {Job: "A"},
	} {
		p := &Printer{report: report{}}
		p.hear([]byte(`{"print":{"gcode_state":"RUNNING",` + said + `}}`))
		if got := p.current(); got.File != want.File || got.Job != want.Job || got.Plate != want.Plate {
			t.Errorf("%s gives %q, %q and %d, want %q, %q and %d", said, got.File, got.Job, got.Plate, want.File, want.Job, want.Plate)
		}
	}
}

func TestEveryPrintHasItsOwnRoundAndPieces(t *testing.T) {
	p := &Printer{report: report{}}
	p.hear([]byte(`{"print":{"gcode_state":"RUNNING","s_obj":[7]}}`))
	first := p.current()
	p.hear([]byte(`{"print":{"gcode_state":"PAUSE"}}`))
	if same := p.current(); same.Round != first.Round || !slices.Equal(same.Skipped, []int{7}) {
		t.Errorf("a pause changes the round from %d to %d with %v skipped", first.Round, same.Round, same.Skipped)
	}
	p.hear([]byte(`{"print":{"gcode_state":"FINISH"}}`))
	p.hear([]byte(`{"print":{"gcode_state":"PREPARE"}}`))
	if next := p.current(); next.Round == first.Round || len(next.Skipped) != 0 {
		t.Errorf("the next print has the round %d after %d, and %v skipped", next.Round, first.Round, next.Skipped)
	}
}

func TestTheFreeSpaceComesFromTheReportOrTheCard(t *testing.T) {
	for name, c := range map[string]struct {
		report, card string
		want         int64
		ok           bool
	}{
		"the report":   {`,"device":{"cam":{"tl_external_free_kb":2048}}`, "1", 2 << 20, true},
		"the card":     {"", "123456", 123456, true},
		"none of them": {"", "", 0, false},
	} {
		fake := bambutest.Start(t, bambutest.Serial)
		fake.Free = c.card
		p := connected(t, fake, "IDLE")
		p.hear([]byte(`{"print":{"gcode_state":"IDLE"` + c.report + `}}`))
		p.hear([]byte(`{"print":{"device":{"cam":{}}}}`))
		if got, ok := p.Free(t.Context()); got != c.want || ok != c.ok {
			t.Errorf("%s: Free = %d and %v, want %d and %v", name, got, ok, c.want, c.ok)
		}
	}
}

func TestTheLight(t *testing.T) {
	for said, want := range map[string]error{
		// Some printers answer, and others only report the light.
		`{"system":{"sequence_id":"SEQUENCE","command":"ledctrl","result":"success"}}`:                          nil,
		`{"print":{"lights_report":[{"node":"work_light","mode":"on"},{"node":"chamber_light","mode":"off"}]}}`: nil,
		`{"system":{"sequence_id":"SEQUENCE","result":"failed","reason":"mqtt message verify failed"}}`:         printer.ErrDeveloper,
	} {
		fake := bambutest.Start(t, bambutest.Serial)
		fake.Answer = said
		p := connected(t, fake, "RUNNING")
		if p.Status().Light != nil {
			t.Error("a printer that tells of no light has one")
		}
		p.hear([]byte(`{"print":{"lights_report":[{"node":"chamber_light","mode":"on"}]}}`))

		err := p.Light(t.Context(), false)

		if light := p.Status().Light; !errors.Is(err, want) || light == nil || *light != (want != nil) {
			t.Errorf("%s gives %v and the light %v, want %v", said, err, light, want)
		}
		if sent := fake.Requests()[1]; !strings.Contains(sent, `{"system":{`) || !strings.Contains(sent, `"led_mode":"off"`) || !strings.Contains(sent, `"led_node":"chamber_light"`) {
			t.Errorf("the printer got %s, want the command for its light", sent)
		}
	}
}

func TestALightThatStaysAsItIsGivesAnError(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	fake.Answer = ""
	p := connected(t, fake, "IDLE")
	p.hear([]byte(`{"print":{"lights_report":[{"node":"chamber_light","mode":"on"}]}}`))
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()

	if err := p.Light(ctx, false); !errors.Is(err, printer.ErrNoAnswer) || !*p.Status().Light {
		t.Errorf("Light gives %v, want %v and the light as it was", err, printer.ErrNoAnswer)
	}
}
