package usportal

import (
	"fmt"
	"strings"
)

// Pure-Go zero-dependency Byte-Mode QR Code encoder (Versions 1..10, Error Correction Level L)
// implementing ISO/IEC 18004 finder/alignment/timing patterns, GF(256) Reed-Solomon ECC,
// mask penalty selection, and crisp inline SVG rendering so QR codes are genuinely scannable.

type qrVersionSpec struct {
	version       int
	size          int
	totalCodeword int
	ecPerBlock    int
	blocksG1      int
	dataPerG1     int
	blocksG2      int
	dataPerG2     int
	alignments    []int
}

// ISO/IEC 18004 Level L specifications for versions 1..14 (up to 458 raw bytes, covering long WeChat OAuth2 & payment URLs).
var qrVersionsL = []qrVersionSpec{
	{1, 21, 26, 7, 1, 19, 0, 0, nil},
	{2, 25, 44, 10, 1, 34, 0, 0, []int{6, 18}},
	{3, 29, 70, 15, 1, 55, 0, 0, []int{6, 22}},
	{4, 33, 100, 20, 1, 80, 0, 0, []int{6, 26}},
	{5, 37, 134, 26, 1, 108, 0, 0, []int{6, 30}},
	{6, 41, 172, 18, 2, 68, 0, 0, []int{6, 34}},
	{7, 45, 196, 20, 2, 78, 0, 0, []int{6, 22, 38}},
	{8, 49, 242, 24, 2, 97, 0, 0, []int{6, 24, 42}},
	{9, 53, 292, 30, 2, 116, 0, 0, []int{6, 26, 46}},
	{10, 57, 346, 18, 2, 68, 2, 69, []int{6, 28, 50}},
	{11, 61, 404, 20, 4, 81, 0, 0, []int{6, 30, 54}},
	{12, 65, 466, 24, 2, 92, 2, 93, []int{6, 32, 58}},
	{13, 69, 532, 26, 4, 107, 0, 0, []int{6, 34, 62}},
	{14, 73, 581, 30, 3, 115, 1, 116, []int{6, 26, 46, 66}},
}

// RenderQRSVG encodes content into a real scannable ISO/IEC 18004 QR code SVG using default 220px dimensions.
func RenderQRSVG(content string) string {
	return GenerateQRCodeSVG(content, 220)
}

// GenerateQRCodeSVG encodes content into a real scannable QR code SVG string.
func GenerateQRCodeSVG(content string, pixelSize int) string {
	if pixelSize <= 0 {
		pixelSize = 220
	}
	matrix, ok := encodeQRCodeMatrix([]byte(content))
	if !ok {
		// Fallback for excessively long payloads (>458 bytes): truncate safely to version 14 max.
		if len(content) > 455 {
			matrix, ok = encodeQRCodeMatrix([]byte(content[:455]))
		}
		if !ok {
			return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 21 21"><rect width="21" height="21" fill="#fff"/></svg>`, pixelSize, pixelSize)
		}
	}

	n := len(matrix)
	quiet := 4
	total := n + quiet*2
	var b strings.Builder
	b.Grow(n * n * 16)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, pixelSize, pixelSize, total, total)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, total, total)
	b.WriteString(`<path fill="#111827" d="`)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if matrix[y][x] {
				fmt.Fprintf(&b, "M%d,%dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

func encodeQRCodeMatrix(payload []byte) ([][]bool, bool) {
	var spec *qrVersionSpec
	for i := range qrVersionsL {
		v := &qrVersionsL[i]
		dataCap := v.blocksG1*v.dataPerG1 + v.blocksG2*v.dataPerG2
		// Mode indicator (4 bits) + char count (8 bits for v1..9, 16 bits for v10)
		headerBits := 4 + 8
		if v.version >= 10 {
			headerBits = 4 + 16
		}
		neededBytes := (headerBits + len(payload)*8 + 7) / 8
		if neededBytes <= dataCap {
			spec = v
			break
		}
	}
	if spec == nil {
		return nil, false
	}

	dataCap := spec.blocksG1*spec.dataPerG1 + spec.blocksG2*spec.dataPerG2
	bits := make([]bool, 0, dataCap*8)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, ((val>>i)&1) == 1)
		}
	}

	// Byte mode = 0100
	appendBits(0b0100, 4)
	if spec.version >= 10 {
		appendBits(len(payload), 16)
	} else {
		appendBits(len(payload), 8)
	}
	for _, by := range payload {
		appendBits(int(by), 8)
	}
	// Terminator up to 4 zero bits
	rem := dataCap*8 - len(bits)
	if rem > 4 {
		rem = 4
	}
	appendBits(0, rem)
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	dataCodewords := make([]byte, len(bits)/8)
	for i := range dataCodewords {
		var by byte
		for bit := 0; bit < 8; bit++ {
			if bits[i*8+bit] {
				by |= 1 << (7 - bit)
			}
		}
		dataCodewords[i] = by
	}
	padBytes := []byte{0xEC, 0x11}
	for i := 0; len(dataCodewords) < dataCap; i++ {
		dataCodewords = append(dataCodewords, padBytes[i%2])
	}

	// Split into blocks and compute Reed-Solomon ECC
	numBlocks := spec.blocksG1 + spec.blocksG2
	dataBlocks := make([][]byte, 0, numBlocks)
	ecBlocks := make([][]byte, 0, numBlocks)
	offset := 0
	genPoly := rsGeneratorPoly(spec.ecPerBlock)
	for i := 0; i < spec.blocksG1; i++ {
		blk := dataCodewords[offset : offset+spec.dataPerG1]
		offset += spec.dataPerG1
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsComputeRemainder(blk, genPoly))
	}
	for i := 0; i < spec.blocksG2; i++ {
		blk := dataCodewords[offset : offset+spec.dataPerG2]
		offset += spec.dataPerG2
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsComputeRemainder(blk, genPoly))
	}

	// Interleave data codewords + EC codewords
	finalCodewords := make([]byte, 0, spec.totalCodeword)
	maxDataLen := spec.dataPerG1
	if spec.dataPerG2 > maxDataLen {
		maxDataLen = spec.dataPerG2
	}
	for i := 0; i < maxDataLen; i++ {
		for _, blk := range dataBlocks {
			if i < len(blk) {
				finalCodewords = append(finalCodewords, blk[i])
			}
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for _, ec := range ecBlocks {
			finalCodewords = append(finalCodewords, ec[i])
		}
	}

	// Build base function matrix
	n := spec.size
	baseMod := make([][]bool, n)
	isFunc := make([][]bool, n)
	for i := 0; i < n; i++ {
		baseMod[i] = make([]bool, n)
		isFunc[i] = make([]bool, n)
	}
	setFunc := func(x, y int, dark bool) {
		if x >= 0 && x < n && y >= 0 && y < n {
			baseMod[y][x] = dark
			isFunc[y][x] = true
		}
	}

	// Finder patterns + separators
	drawFinder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := cx+dx, cy+dy
				if x < 0 || x >= n || y < 0 || y >= n {
					continue
				}
				adx, ady := dx, dy
				if adx < 0 {
					adx = -adx
				}
				if ady < 0 {
					ady = -ady
				}
				dist := adx
				if ady > dist {
					dist = ady
				}
				dark := dist != 2 && dist != 4
				setFunc(x, y, dark)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(n-4, 3)
	drawFinder(3, n-4)

	// Alignment patterns
	if len(spec.alignments) > 0 {
		for _, ay := range spec.alignments {
			for _, ax := range spec.alignments {
				if (ax == 6 && ay == 6) || (ax == 6 && ay == n-7) || (ax == n-7 && ay == 6) {
					continue
				}
				for dy := -2; dy <= 2; dy++ {
					for dx := -2; dx <= 2; dx++ {
						adx, ady := dx, dy
						if adx < 0 {
							adx = -adx
						}
						if ady < 0 {
							ady = -ady
						}
						dist := adx
						if ady > dist {
							dist = ady
						}
						setFunc(ax+dx, ay+dy, dist != 1)
					}
				}
			}
		}
	}

	// Timing patterns
	for i := 0; i < n; i++ {
		if !isFunc[6][i] {
			setFunc(i, 6, i%2 == 0)
		}
		if !isFunc[i][6] {
			setFunc(6, i, i%2 == 0)
		}
	}

	// Reserve format info & dark module
	setFunc(8, n-8, true)
	for i := 0; i <= 8; i++ {
		if i != 6 {
			setFunc(8, i, false)
			setFunc(i, 8, false)
		}
	}
	for i := 0; i < 8; i++ {
		setFunc(n-1-i, 8, false)
	}
	for i := 0; i < 7; i++ {
		setFunc(8, n-1-i, false)
	}

	// Version info for versions >= 7
	if spec.version >= 7 {
		vBits := qrVersionInfoBits(spec.version)
		for i := 0; i < 18; i++ {
			bit := ((vBits >> i) & 1) == 1
			a := n - 11 + i%3
			b := i / 3
			setFunc(a, b, bit)
			setFunc(b, a, bit)
		}
	}

	// Place data bits in zigzag order
	bitIdx := 0
	totalBits := len(finalCodewords) * 8
	upward := true
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < n; vert++ {
			y := vert
			if upward {
				y = n - 1 - vert
			}
			for j := 0; j < 2; j++ {
				x := right - j
				if !isFunc[y][x] {
					dark := false
					if bitIdx < totalBits {
						dark = ((finalCodewords[bitIdx/8] >> (7 - bitIdx%8)) & 1) == 1
					}
					baseMod[y][x] = dark
					bitIdx++
				}
			}
		}
		upward = !upward
	}

	// Evaluate all 8 masks and choose lowest penalty
	bestPenalty := int(^uint(0) >> 1)
	var bestMatrix [][]bool
	for mask := 0; mask < 8; mask++ {
		cand := make([][]bool, n)
		for y := 0; y < n; y++ {
			cand[y] = make([]bool, n)
			copy(cand[y], baseMod[y])
			for x := 0; x < n; x++ {
				if !isFunc[y][x] && qrMaskCondition(mask, x, y) {
					cand[y][x] = !cand[y][x]
				}
			}
		}
		applyFormatBits(cand, mask)
		p := computeQRPenalty(cand)
		if p < bestPenalty {
			bestPenalty = p
			bestMatrix = cand
		}
	}
	return bestMatrix, true
}

func qrMaskCondition(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return (x*y)%2+(x*y)%3 == 0
	case 6:
		return ((x*y)%2+(x*y)%3)%2 == 0
	case 7:
		return ((x+y)%2+(x*y)%3)%2 == 0
	default:
		return false
	}
}

func qrFormatInfoBits(mask int) int {
	// ISO/IEC 18004 Level L format indicator = 01 (BCH(15,5) generator 0x537, XOR mask 0x5412)
	data := (0b01 << 3) | (mask & 0x07)
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	return ((data << 10) | rem) ^ 0x5412
}

func applyFormatBits(m [][]bool, mask int) {
	bits := qrFormatInfoBits(mask)
	n := len(m)

	// ISO/IEC 18004 Figure 25: bit 14 is MSB, bit 0 is LSB.
	bitAt := func(b int) bool {
		return ((bits >> b) & 1) == 1
	}

	// 1. Top-left format strip (15 bits, bit 14 -> bit 0):
	//    bit 14..9 -> m[8][0..5]
	//    bit 8     -> m[8][7]
	//    bit 7     -> m[8][8]
	//    bit 6     -> m[7][8]
	//    bit 5..0  -> m[5..0][8]
	for col := 0; col <= 5; col++ {
		m[8][col] = bitAt(14 - col)
	}
	m[8][7] = bitAt(8)
	m[8][8] = bitAt(7)
	m[7][8] = bitAt(6)
	for row := 5; row >= 0; row-- {
		m[row][8] = bitAt(row)
	}

	// 2. Split format strip (bottom-left 7 bits + top-right 8 bits):
	//    bit 14..8 -> m[n-1..n-7][8]
	//    m[n-8][8] -> MUST remain constant dark module (true)!
	//    bit 7..0  -> m[8][n-8..n-1]
	for i := 0; i < 7; i++ {
		m[n-1-i][8] = bitAt(14 - i)
	}
	m[n-8][8] = true
	for i := 0; i < 8; i++ {
		m[8][n-8+i] = bitAt(7 - i)
	}
}

func qrVersionInfoBits(ver int) int {
	rem := ver
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	return (ver << 12) | rem
}

func computeQRPenalty(m [][]bool) int {
	n := len(m)
	penalty := 0
	// Rule 1: adjacent modules in row/col
	for y := 0; y < n; y++ {
		runColor := m[y][0]
		runLen := 1
		for x := 1; x < n; x++ {
			if m[y][x] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					penalty += 3 + (runLen - 5)
				}
				runColor = m[y][x]
				runLen = 1
			}
		}
		if runLen >= 5 {
			penalty += 3 + (runLen - 5)
		}
	}
	for x := 0; x < n; x++ {
		runColor := m[0][x]
		runLen := 1
		for y := 1; y < n; y++ {
			if m[y][x] == runColor {
				runLen++
			} else {
				if runLen >= 5 {
					penalty += 3 + (runLen - 5)
				}
				runColor = m[y][x]
				runLen = 1
			}
		}
		if runLen >= 5 {
			penalty += 3 + (runLen - 5)
		}
	}
	// Rule 2: 2x2 blocks
	for y := 0; y < n-1; y++ {
		for x := 0; x < n-1; x++ {
			c := m[y][x]
			if c == m[y][x+1] && c == m[y+1][x] && c == m[y+1][x+1] {
				penalty += 3
			}
		}
	}
	// Rule 4: dark ratio balance
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if m[y][x] {
				dark++
			}
		}
	}
	total := n * n
	k := (dark*20 - total*10)
	if k < 0 {
		k = -k
	}
	penalty += (k / total) * 10
	return penalty
}

// GF(256) with primitive polynomial 0x11D for QR Reed-Solomon ECC.
func gfMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		if (z & 0x80) != 0 {
			z = (z << 1) ^ 0x1D
		} else {
			z <<= 1
		}
		if ((y >> i) & 1) != 0 {
			z ^= x
		}
	}
	return z
}

func rsGeneratorPoly(degree int) []byte {
	poly := make([]byte, degree)
	poly[degree-1] = 1
	var root byte = 1
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			poly[j] = gfMul(poly[j], root)
			if j+1 < degree {
				poly[j] ^= poly[j+1]
			}
		}
		root = gfMul(root, 0x02)
	}
	return poly
}

func rsComputeRemainder(data, gen []byte) []byte {
	rem := make([]byte, len(gen))
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, g := range gen {
			rem[i] ^= gfMul(g, factor)
		}
	}
	return rem
}
