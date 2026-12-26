package bambu

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/print-station/internal/bambu/bambutest"
	"github.com/agentic-software-engineers/print-station/internal/printer"
)

func addressOf(p *bambutest.Printer) Address {
	return Address{
		Host: "127.0.0.1", Serial: bambutest.Serial, AccessCode: bambutest.AccessCode,
		MQTTPort: p.MQTTPort, CameraPort: p.CameraPort,
	}
}

// until waits for something that happens in the background.
func until(t *testing.T, what string, happened func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if happened() {
			return
		}
	}
	t.Fatalf("waited 10 seconds in vain: %s", what)
}

func TestFindReadsTheSerialNumberFromTheCertificate(t *testing.T) {
	a := addressOf(bambutest.Start(t, bambutest.Serial))
	a.Serial = ""

	serial, err := Find(t.Context(), a)

	if err != nil || serial != bambutest.Serial {
		t.Errorf("Find = %q and %v, want %q", serial, err, bambutest.Serial)
	}
}

func TestFindSaysWhatIsWrong(t *testing.T) {
	wrongCode := addressOf(bambutest.Start(t, bambutest.Serial))
	wrongCode.AccessCode = "00000000"
	otherDevice := addressOf(bambutest.Start(t, "router.example"))
	nothing := addressOf(bambutest.Start(t, bambutest.Serial))
	nothing.MQTTPort = 1
	for name, c := range map[string]struct {
		address Address
		want    error
	}{
		"a wrong access code": {wrongCode, printer.ErrAccess},
		"another device":      {otherDevice, printer.ErrOther},
		"no device":           {nothing, printer.ErrUnreachable},
	} {
		if _, err := Find(t.Context(), c.address); !errors.Is(err, c.want) {
			t.Errorf("%s: Find gives %v, want %v", name, err, c.want)
		}
	}
}

func TestAConnectedPrinterTellsItsStatus(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)

	p := Connect(addressOf(fake))
	defer p.Close()

	until(t, "the status arrives", func() bool { return p.Status().State == printer.Printing })
	if progress := p.Status().Progress; progress == nil || *progress != 42 {
		t.Errorf("the progress is %v, want 42", progress)
	}
	want := []string{"device/" + bambutest.Serial + "/request " + fullStatus}
	if got := fake.Requests(); !slices.Equal(got, want) {
		t.Errorf("the printer got %q, want nothing but the question for its status", got)
	}
}

func TestAPrinterThatIsAwayIsOffline(t *testing.T) {
	p := Connect(Address{Host: "127.0.0.1", MQTTPort: 1})
	defer p.Close()

	if got := p.Status().State; got != printer.Offline {
		t.Errorf("the state is %q, want %q", got, printer.Offline)
	}
}

func TestThePictureIsSharedForAMoment(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	p := &Printer{address: addressOf(fake)}

	for range 3 {
		picture, err := p.Picture(t.Context())
		if err != nil || !bytes.Equal(picture, fake.Image) {
			t.Fatalf("Picture = %q and %v, want the picture", picture, err)
		}
	}

	if got := fake.Pictures(); got != 1 {
		t.Errorf("the camera sent %d pictures, want 1", got)
	}
}

func TestTheCameraNeedsTheAccessCodeAndSendsAPicture(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	wrong := addressOf(fake)
	wrong.AccessCode = "00000000"
	if _, err := takePicture(t.Context(), wrong); !errors.Is(err, printer.ErrNoPicture) {
		t.Errorf("with a wrong code: %v, want %v", err, printer.ErrNoPicture)
	}

	other := bambutest.Start(t, bambutest.Serial)
	other.Image = []byte("no picture")
	if _, err := takePicture(t.Context(), addressOf(other)); !errors.Is(err, printer.ErrNoPicture) {
		t.Errorf("with something else than a picture: %v, want %v", err, printer.ErrNoPicture)
	}
}

func TestTheAccessCodeGoesToNoOtherDevice(t *testing.T) {
	fake := bambutest.Start(t, "0300TEST0000002")

	_, err := takePicture(t.Context(), addressOf(fake))

	if !errors.Is(err, printer.ErrOther) || fake.Pictures() != 0 {
		t.Errorf("another printer gives %v and sent %d pictures, want %v and none", err, fake.Pictures(), printer.ErrOther)
	}
}

func TestTheReportKeepsWhatDidNotChange(t *testing.T) {
	r := report{}
	r.merge([]byte(`{"print":{"gcode_state":"RUNNING","subtask_name":"Dragon","mc_percent":79,"mc_remaining_time":90,"layer_num":189,"total_layer_num":240,"nozzle_temper":220.2,"nozzle_target_temper":220}}`))
	r.merge([]byte(`{"print":{"mc_percent":80}}`))
	r.merge([]byte(`{"system":{"led":"on"}}`))
	r.merge([]byte(`no JSON`))
	at := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)

	s := r.status(at)

	if s.State != printer.Printing || s.Job != "Dragon" || *s.Progress != 80 || *s.Layer != 189 || *s.Layers != 240 || *s.Nozzle != 220.2 {
		t.Errorf("the status is %+v, want the values of both messages", s)
	}
	if s.FinishAt == nil || !s.FinishAt.Equal(at.Add(90*time.Minute)) {
		t.Errorf("the print ends at %v, want 90 minutes after the report", s.FinishAt)
	}
	if s.Bed != nil {
		t.Errorf("the bed has %v, want nothing before the printer says so", *s.Bed)
	}
}

func TestTheStatesOfThePrinter(t *testing.T) {
	for said, want := range map[string]printer.State{
		`"IDLE"`: printer.Idle, `"PREPARE"`: printer.Preparing, `"RUNNING"`: printer.Printing, `"PAUSE"`: printer.Paused,
		`"FINISH"`: printer.Finished, `"FAILED"`: printer.Failed, `"NEW"`: printer.Unknown, `7`: printer.Unknown,
	} {
		r := report{}
		r.merge([]byte(`{"print":{"mc_percent":100,"gcode_state":` + said + `}}`))

		s := r.status(time.Now())

		if s.State != want {
			t.Errorf("%s is %q, want %q", said, s.State, want)
		}
		if want == printer.Idle && s.Progress != nil {
			t.Errorf("an idle printer shows the progress %d of its last print", *s.Progress)
		}
	}
}

func TestTheErrorsAreWrittenTheWayOfTheMaker(t *testing.T) {
	r := report{}
	r.merge([]byte(`{"print":{"print_error":83935249,"hms":[{"attr":50335744,"code":65543}]}}`))

	got := strings.Join(r.status(time.Now()).Errors, ", ")

	if want := "0500-C011, HMS 0300-1000-0001-0007"; got != want {
		t.Errorf("the errors are %q, want %q", got, want)
	}
}
