package neogeo

import (
	"encoding/binary"
	"flag"
	"os"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

var wavOut = flag.String("wav", "", "write captured audio to this WAV file")

// TestWriteWAV captures the emulated audio so it can be listened to or
// analysed offline.
func TestWriteWAV(t *testing.T) {
	if *cartFlag == "" || *wavOut == "" {
		t.Skip("need -cart and -wav")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	var pcm []int16
	buf := make([]int16, 8192)
	for f := 0; f < *framesArg; f++ {
		sys.RunFrame()
		for {
			n := sys.YM.ReadSamples(buf)
			if n == 0 {
				break
			}
			pcm = append(pcm, buf[:n]...)
		}
	}
	f, err := os.Create(*wavOut)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	rate := uint32(sys.YM.SampleRate())
	dataLen := uint32(len(pcm) * 2)
	w := func(v any) { binary.Write(f, binary.LittleEndian, v) }
	f.WriteString("RIFF")
	w(uint32(36 + dataLen))
	f.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1))  // PCM
	w(uint16(2))  // stereo
	w(rate)       // sample rate
	w(rate * 4)   // byte rate
	w(uint16(4))  // block align
	w(uint16(16)) // bits
	f.WriteString("data")
	w(dataLen)
	w(pcm)
	t.Logf("wrote %s: %d frames at %d Hz", *wavOut, len(pcm)/2, rate)
}
