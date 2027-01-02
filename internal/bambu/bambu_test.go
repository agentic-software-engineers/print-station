package bambu

import (
	"bytes"
	"context"
	"errors"
	"net"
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
		MQTTPort: p.MQTTPort, CameraPort: p.CameraPort, StoragePort: p.StoragePort,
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
	// The serial numbers of an A2L are longer.
	for _, want := range []string{bambutest.Serial, "26A00TEST000000001"} {
		a := addressOf(bambutest.Start(t, want))
		a.Serial = ""

		serial, err := Find(t.Context(), a)

		if err != nil || serial != want {
			t.Errorf("Find = %q and %v, want %q", serial, err, want)
		}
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

func TestEveryoneWatchesThroughOneConnection(t *testing.T) {
	fake := bambutest.Start(t, bambutest.Serial)
	c := &camera{address: addressOf(fake)}
	defer c.close()

	for range 5 {
		picture, err := c.look(t.Context())
		if err != nil || !bytes.Equal(picture, fake.Image) {
			t.Fatalf("look = %q and %v, want the picture", picture, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if got := fake.Viewers(); got != 1 {
		t.Errorf("the camera had %d viewers, want 1", got)
	}
}

func TestTheCameraRestsWhenNobodyWatches(t *testing.T) {
	c := &camera{address: addressOf(bambutest.Start(t, bambutest.Serial)), patience: 50 * time.Millisecond}
	if _, err := c.look(t.Context()); err != nil {
		t.Fatal(err)
	}

	until(t, "the camera is left alone", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.stop == nil
	})

	if _, err := c.look(t.Context()); err != nil {
		t.Errorf("the next one who looks gets %v, want a picture", err)
	}
	c.close()
}

func TestTheCameraSaysThatThereIsNoPicture(t *testing.T) {
	wrongCode := addressOf(bambutest.Start(t, bambutest.Serial))
	wrongCode.AccessCode = "00000000"
	noPicture := bambutest.Start(t, bambutest.Serial)
	noPicture.Image = []byte("no picture")
	otherPrinter := bambutest.Start(t, "0300TEST0000002")
	for name, c := range map[string]struct {
		address Address
		want    error
	}{
		"a wrong access code":           {wrongCode, printer.ErrNoPicture},
		"something else than a picture": {addressOf(noPicture), printer.ErrNoPicture},
		"another printer":               {addressOf(otherPrinter), printer.ErrOther},
	} {
		if _, err := (&camera{address: c.address}).look(t.Context()); !errors.Is(err, c.want) {
			t.Errorf("%s: look gives %v, want %v", name, err, c.want)
		}
	}
	if otherPrinter.Viewers() != 0 {
		t.Error("another printer got the access code")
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

func TestTheErrorsSayWhatTheyMean(t *testing.T) {
	for code, want := range map[string]printer.ProblemKind{
		"0300-8004":               printer.FilamentEmpty,
		"0702-8011":               printer.FilamentEmpty,
		"1200-8010":               printer.FilamentStuck,
		"07FF-8003":               printer.FilamentStuck,
		"0700-8007":               printer.NozzleClogged,
		"0500-400C":               printer.CardMissing,
		"0300-400C":               printer.Canceled,
		"HMS 0701-2200-0002-0001": printer.FilamentEmpty,
		"HMS 0700-2000-0003-0002": printer.FilamentSwitched,
		"HMS 1200-3000-0002-0002": printer.TagUnread,
		"HMS 0300-0100-0001-0003": printer.HeatWrong,
		"HMS 0500-0200-0002-0001": printer.NoInternet,
		// At the roll outside, the code asks whether filament comes out.
		"07FF-8007": printer.OtherProblem,
		// The AMS dries with the power of the printer, and no slot is empty.
		"HMS 0700-2500-0002-0001": printer.OtherProblem,
		// The voltage is wrong, not the heat.
		"HMS 0300-0100-0001-000E": printer.OtherProblem,
		"0300-FFFF":               printer.OtherProblem,
	} {
		if got := problem(code); got.Kind != want || got.Code != code {
			t.Errorf("%s is %q, want %q", code, got.Kind, want)
		}
	}
}

func TestEveryErrorLeadsToTheHelpOfTheMaker(t *testing.T) {
	r := report{}
	r.merge([]byte(`{"print":{"print_error":50364420,"hms":[{"attr":117448704,"code":131073}]}}`))

	got := r.status(time.Now()).Problems

	want := []printer.Problem{
		{Code: "0300-8004", Kind: printer.FilamentEmpty, Help: "https://wiki.bambulab.com/en/hms/error-code"},
		{Code: "HMS 0700-2000-0002-0001", Kind: printer.FilamentEmpty, Help: "https://e.bambulab.com/index.php?e=0700200000020001&s=device_hms&lang={language}"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the problems are %v, want %v", got, want)
	}
}

func TestAPictureThatFailsDoesNotTurnIntoAnOldOne(t *testing.T) {
	c := &camera{picture: []byte("old"), next: newShot(), stop: func() {}}
	got := make(chan error, 1)
	go func() {
		_, err := c.look(t.Context())
		got <- err
	}()
	until(t, "someone waits", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return !c.looked.IsZero()
	})

	c.end(printer.ErrNoPicture)
	// The next one who looks starts anew before the first one gets to read the answer.
	c.mu.Lock()
	c.next, c.stop = newShot(), func() {}
	c.mu.Unlock()

	if err := <-got; !errors.Is(err, printer.ErrNoPicture) {
		t.Errorf("look gives %v, want %v", err, printer.ErrNoPicture)
	}
}

func TestTheWaitForTheCardEndsWithTheRequest(t *testing.T) {
	p := &Printer{card: make(chan struct{}, 1)}
	p.card <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := p.Stored(ctx); !errors.Is(err, printer.ErrStorage) {
		t.Errorf("Stored gives %v while another one uses the card, want %v", err, printer.ErrStorage)
	}
}

func TestAPrinterThatSaysNothingIsUnreachable(t *testing.T) {
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err = Address{Host: "127.0.0.1"}.dial(ctx, listener.Addr().(*net.TCPAddr).Port)

	if !errors.Is(err, printer.ErrUnreachable) {
		t.Errorf("dial gives %v, want %v", err, printer.ErrUnreachable)
	}
}
