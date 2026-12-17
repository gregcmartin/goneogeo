//go:build ignore

//kage:unit pixels

package main

// One Scale2x pass. The four quadrants of a source pixel each have
// two adjacent neighbours. Extend their shared colour into that corner
// only when the opposite neighbours differ. Clamp to the image edges
// so the texture atlas never contributes a colour.
func Fragment(_ vec4, src vec2, _ vec4) vec4 {
	lo := imageSrc0Origin() + vec2(0.5)
	hi := lo + imageSrc0Size() - vec2(1)
	p := floor(src) + vec2(0.5)
	d := sign(src - p)
	dx, dy := vec2(d.x, 0), vec2(0, d.y)
	x := imageSrc0UnsafeAt(clamp(p+dx, lo, hi))
	y := imageSrc0UnsafeAt(clamp(p+dy, lo, hi))
	if x == y && x != imageSrc0UnsafeAt(clamp(p-dx, lo, hi)) &&
		y != imageSrc0UnsafeAt(clamp(p-dy, lo, hi)) {
		return x
	}
	return imageSrc0UnsafeAt(p)
}
