package devices

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"io"
	"testing"
	"time"
)

// stub is a bridge with set phones, or a set error.
type stub struct {
	phones []Phone
	err    error
	copied []string
}

func (s *stub) Phones(context.Context) ([]Phone, error) { return s.phones, s.err }
func (s *stub) Media(_ context.Context, serial string) ([]Media, error) {
	return []Media{{Path: "/of/" + serial, Name: serial}}, nil
}
func (s *stub) Copy(_ context.Context, serial, file string, to io.Writer) error {
	s.copied = append(s.copied, serial+" "+file)
	return nil
}
func (s *stub) Remove(context.Context, string, []string) error      { return nil }
func (s *stub) Screenshot(context.Context, string, io.Writer) error { return nil }

func TestEveryReachesEachPhoneByItsOwnBridge(t *testing.T) {
	android := &stub{phones: []Phone{{Serial: "A1", Platform: Android}}}
	harmony := &stub{err: ErrNoHDC}
	apple := &stub{phones: []Phone{{Serial: "I1", Platform: IPhone}, {Serial: "A1", Platform: IPhone}}}
	e := &Every{Bridges: []Bridge{android, harmony, apple}}
	ctx := context.Background()
	phones, err := e.Phones(ctx)
	if err != nil || len(phones) != 2 || phones[0].Serial != "A1" || phones[1].Serial != "I1" {
		t.Fatalf("%+v %v", phones, err)
	}
	if err := e.Copy(ctx, "I1", "/x", io.Discard); err != nil || len(apple.copied) != 1 || len(android.copied) != 0 {
		t.Fatalf("%v %v %v", err, apple.copied, android.copied)
	}
	if err := e.Copy(ctx, "A1", "/y", io.Discard); err != nil || len(android.copied) != 1 {
		t.Fatalf("%v %v", err, android.copied)
	}
	if _, err := e.Media(ctx, "Z9"); !errors.Is(err, ErrNoPhone) {
		t.Fatalf("a phone nobody sees: %v", err)
	}
	// A phone plugged in since the last listing is found by listing again.
	fresh := &Every{Bridges: []Bridge{apple}}
	if list, err := fresh.Media(ctx, "I1"); err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
}

func TestEverySaysWhatIsMissing(t *testing.T) {
	ctx := context.Background()
	none := &Every{Bridges: []Bridge{&stub{err: ErrNoADB}, &stub{err: ErrNoHDC}, &stub{err: ErrNoApple}}}
	if _, err := none.Phones(ctx); !errors.Is(err, ErrNoTools) {
		t.Fatalf("nothing here: %v", err)
	}
	broken := errors.New("adb: cannot bind")
	failing := &Every{Bridges: []Bridge{&stub{err: broken}, &stub{err: ErrNoHDC}, &stub{phones: []Phone{}}}}
	if _, err := failing.Phones(ctx); !errors.Is(err, broken) {
		t.Fatalf("a failing kind and no phone: %v", err)
	}
	quiet := &Every{Bridges: []Bridge{&stub{phones: []Phone{}}, &stub{err: ErrNoHDC}, &stub{err: ErrNoApple}}}
	if phones, err := quiet.Phones(ctx); err != nil || len(phones) != 0 {
		t.Fatalf("adb with no phone: %v %v", phones, err)
	}
}

func TestTheDemoPhonesOfEachKind(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	d := &Demo{Now: func() time.Time { return now }}
	ctx := context.Background()
	phones, _ := d.Phones(ctx)
	if len(phones) != 3 || phones[1].Platform != Harmony || phones[2].Platform != IPhone || phones[2].CanScreenshot || phones[2].CanRemove {
		t.Fatalf("%+v", phones)
	}
	list, err := d.Media(ctx, "demo-iphone")
	if err != nil || len(list) != demoFirst || list[len(list)-1].Path != "/DCIM/100APPLE/IMG_0101.PNG" {
		t.Fatalf("%+v %v", list, err)
	}
	// The first and the fourth are the home screen, alike; the others are not.
	pictures := map[string][]byte{}
	for _, m := range list {
		var buf bytes.Buffer
		if err := d.Copy(ctx, "demo-iphone", m.Path, &buf); err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(buf.Bytes())); err != nil {
			t.Fatalf("%s: %v", m.Name, err)
		}
		pictures[m.Name] = buf.Bytes()
	}
	if bytes.Equal(pictures["IMG_0101.PNG"], pictures["IMG_0102.PNG"]) || len(pictures["IMG_0101.PNG"]) == 0 {
		t.Error("the home screen looks like an app's")
	}
	if err := d.Screenshot(ctx, "demo-iphone", io.Discard); !errors.Is(err, ErrCannotShoot) {
		t.Errorf("iPhone screenshot: %v", err)
	}
	if err := d.Remove(ctx, "demo-iphone", []string{list[0].Path}); !errors.Is(err, ErrCannotRemove) {
		t.Errorf("iPhone remove: %v", err)
	}
	if err := d.Remove(ctx, "demo-harmony", nil); err != nil {
		t.Errorf("HarmonyOS remove: %v", err)
	}
}
