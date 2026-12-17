package frontend

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestScaleShader(t *testing.T) {
	if _, err := ebiten.NewShader(scaleSource); err != nil {
		t.Fatal(err)
	}
}
