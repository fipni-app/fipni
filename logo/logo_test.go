package logo

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"regexp"
	"strings"
	"testing"
)

var names = []string{On, Off, Stopped}

// The pictures belong to the logo that is here now.
func TestThePicturesAreMadeFromThisLogo(t *testing.T) {
	list, err := os.ReadFile("made-from.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(plain(list)), "\n")
	if len(lines) != 3 {
		t.Fatalf("made-from.txt has %d lines, want 3", len(lines))
	}
	for _, line := range lines {
		sum, name, _ := strings.Cut(line, "  ")
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(plain(b)))); got != sum {
			t.Errorf("%s was changed, and the pictures were not made again: run logo/make.sh, look at logo/look.png and commit the folder", name)
		}
	}
}

// plain undoes what Git does to the ends of lines on Windows.
func plain(b []byte) string { return strings.ReplaceAll(string(b), "\r\n", "\n") }

// The header of the READMEs is the logo, unchanged, and the word next to it: dark letters for a
// light page, white ones for a dark page. It needs no font, and has no background.
func TestTheWordmarks(t *testing.T) {
	texts := map[string]string{}
	for _, name := range []string{"logo", "wordmark-light", "wordmark-dark"} {
		b, err := os.ReadFile(name + ".svg")
		if err != nil {
			t.Fatal(err)
		}
		texts[name] = plain(b)
	}
	shapes := regexp.MustCompile(`(?s)<svg[^>]*>(.*)</svg>`).FindStringSubmatch(strings.TrimSpace(texts["logo"]))[1]
	for name, color := range map[string]string{"wordmark-light": "#15171c", "wordmark-dark": "#ffffff"} {
		before, after, ok := strings.Cut(texts[name], shapes+"</svg>")
		if !ok || strings.Count(before, "<") != 2 || strings.Count(after, "<") != 2 {
			t.Errorf("%s.svg is not the logo of logo.svg and one shape, the word: run logo/make.sh", name)
		}
		if !strings.HasPrefix(after, `<path fill="`+color+`"`) {
			t.Errorf("%s.svg: the word is not %s", name, color)
		}
	}
	if strings.Replace(texts["wordmark-light"], "#15171c", "#ffffff", 1) != texts["wordmark-dark"] {
		t.Error("the two differ in more than the color of the word")
	}
}

func decoded(t *testing.T, name string) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(PNG(name)))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return img
}

func TestThePictures(t *testing.T) {
	for _, name := range names {
		img := decoded(t, name)
		if size := img.Bounds().Size(); size != image.Pt(64, 64) {
			t.Errorf("%s.png is %v", name, size)
		}
		if _, _, _, a := img.At(63, 63).RGBA(); a != 0 {
			t.Errorf("%s.png has a background", name)
		}
		// The sizes that Windows asks for, from the list at the beginning of the file.
		ico := ICO(name)
		if len(ico) < 6 || !bytes.Equal(ico[:4], []byte{0, 0, 1, 0}) {
			t.Fatalf("%s.ico is no icon", name)
		}
		var sizes []int
		for i := range int(binary.LittleEndian.Uint16(ico[4:])) {
			entry := ico[6+16*i:]
			sizes = append(sizes, int(entry[0]))
			if end := binary.LittleEndian.Uint32(entry[8:]) + binary.LittleEndian.Uint32(entry[12:]); int(end) > len(ico) {
				t.Errorf("%s.ico is cut off", name)
			}
		}
		if fmt.Sprint(sizes) != "[16 20 24 32 40 48 64]" {
			t.Errorf("%s.ico has the sizes %v", name, sizes)
		}
	}
	if PNG("another") != nil || ICO("") != nil {
		t.Error("there is a picture that nobody made")
	}
}

// Whoever cannot tell the colors apart sees which one it is by its shape: by where there is
// something and where there is nothing.
func TestTheShapesDiffer(t *testing.T) {
	for i, one := range names {
		for _, other := range names[i+1:] {
			a, b := decoded(t, one), decoded(t, other)
			differ := 0
			for y := range 64 {
				for x := range 64 {
					_, _, _, p := a.At(x, y).RGBA()
					_, _, _, q := b.At(x, y).RGBA()
					if (p > 0x8000) != (q > 0x8000) {
						differ++
					}
				}
			}
			if differ < 64*64/20 {
				t.Errorf("%s and %s differ in only %d of %d points", one, other, differ, 64*64)
			}
		}
	}
}
