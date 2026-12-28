package agent

// Size and number of pictures of the scrolling stand-in screen.
const FakeW, FakeH, FakeFrames = 640, 480, 120

// FakeScreen is picture n of the scrolling stand-in screen, BGRA: a document that scrolls under a fixed title bar.
func FakeScreen(n int) []byte {
	pix := make([]byte, FakeW*FakeH*4)
	off := n * 11
	for y := 0; y < FakeH; y++ {
		for x := 0; x < FakeW; x++ {
			v := byte(245)
			if d := y + off; y < 40 {
				v = 60
			} else if d%18 < 11 && (uint32(d*7919+x/3)*2654435761)>>29 < 3 {
				v = byte(30 + d/18%8*12)
			}
			i := (y*FakeW + x) * 4
			pix[i], pix[i+1], pix[i+2], pix[i+3] = v, v, v/2+40, 255
		}
	}
	return pix
}
