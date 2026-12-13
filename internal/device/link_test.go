package device

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"
)

type cable struct {
	reads  []string
	writes []string
}

func (c *cable) Read(buf []byte) (int, error) {
	if len(c.reads) == 0 {
		return 0, io.EOF
	}
	n := copy(buf, c.reads[0])
	if n == len(c.reads[0]) {
		c.reads = c.reads[1:]
	} else {
		c.reads[0] = c.reads[0][n:]
	}
	return n, nil
}
func (c *cable) Write(p []byte) (int, error) {
	c.writes = append(c.writes, string(p))
	return len(p), nil
}

type display struct {
	state  string
	inputs []bool
	status string
}

func (d *display) LED() string { return d.state }
func (d *display) Input(p bool) {
	d.inputs = append(d.inputs, p)
	if p {
		d.state = "idle"
	}
}
func (d *display) Device(s string) { d.status = s }

func TestLinkHandshakesAndResendsAfterDisconnect(t *testing.T) {
	d := &display{state: "attention"}
	c := &cable{reads: []string{"AK1 press\nAK1 re", "ady\n", strings.Repeat("x", 60) + "AK1 press\nAK1 touch\n", "AK1 press\n"}}
	if err := Run(context.Background(), c, "COM4", d); err != io.EOF {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.writes, []string{"AK1 hello\n", "AK1 attention\n", "AK1 idle\n"}) || !reflect.DeepEqual(d.inputs, []bool{false, true}) {
		t.Fatal(c.writes, d.inputs)
	}
	c = &cable{reads: []string{"AK1 ready\n"}}
	Run(context.Background(), c, "COM7", d)
	if d.status != "Connected on COM7" || !reflect.DeepEqual(c.writes, []string{"AK1 hello\n", "AK1 idle\n"}) {
		t.Fatal(d.status, c.writes)
	}
}

func TestDashboardFirmwareNegotiation(t *testing.T) {
	for _, tc := range []struct{ ready, want string }{
		{"AK1 ready\n", "AK1 done\n"},
		{"AK1 ready\nAK1 dashboard\n", "AK1 finished\n"},
	} {
		c := &cable{reads: []string{tc.ready}}
		if err := Run(context.Background(), c, "COM8", &display{state: "finished"}); err != io.EOF {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c.writes, []string{"AK1 hello\n", tc.want}) {
			t.Fatal(c.writes)
		}
	}
}
