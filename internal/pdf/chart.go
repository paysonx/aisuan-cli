package pdf

import (
	"image"
	"image/color"
	"math"
	"sort"
)

const (
	chartWidth  = 880
	chartHeight = 340
	chartLeft   = 64
	chartRight  = 24
	chartTop    = 24
	chartBottom = 44
)

// RenderTemperatureChart 用纯 Go 绘制温度曲线 PNG 图像（不依赖外部图形库或字体）。
// 多条曲线按 GPU 序号着色，红色虚线为温度保护阈值；无有效温度样本时返回 nil。
func RenderTemperatureChart(samples []TempSample, threshold float64) image.Image {
	valid := make([]TempSample, 0, len(samples))
	for _, s := range samples {
		if s.HasTemp && !math.IsNaN(s.TempC) && !math.IsInf(s.TempC, 0) {
			valid = append(valid, s)
		}
	}
	if len(valid) == 0 {
		return nil
	}

	gpuSet := map[int]bool{}
	minTemp, maxTemp := valid[0].TempC, valid[0].TempC
	for _, s := range valid {
		gpuSet[s.GPU] = true
		if s.TempC < minTemp {
			minTemp = s.TempC
		}
		if s.TempC > maxTemp {
			maxTemp = s.TempC
		}
	}
	gpus := make([]int, 0, len(gpuSet))
	for g := range gpuSet {
		gpus = append(gpus, g)
	}
	sort.Ints(gpus)

	lo := math.Floor(minTemp - 2)
	hi := math.Ceil(maxTemp + 2)
	if threshold > 0 && threshold < 200 {
		if threshold > hi-1 {
			hi = math.Ceil(threshold + 2)
		}
		if threshold < lo+1 {
			lo = math.Floor(threshold - 2)
		}
	}
	if hi-lo < 4 {
		hi = lo + 4
	}

	img := image.NewRGBA(image.Rect(0, 0, chartWidth, chartHeight))
	bg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	grid := color.RGBA{R: 226, G: 230, B: 236, A: 255}
	axis := color.RGBA{R: 90, G: 98, B: 110, A: 255}
	fill(img, bg)

	plotL := float64(chartLeft)
	plotR := float64(chartWidth - chartRight)
	plotT := float64(chartTop)
	plotB := float64(chartHeight - chartBottom)

	yFor := func(temp float64) float64 {
		ratio := (temp - lo) / (hi - lo)
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
		return plotB - ratio*(plotB-plotT)
	}

	// 网格
	gridColor := grid
	for i := 0; i <= 4; i++ {
		y := int(math.Round(plotT + (plotB-plotT)*float64(i)/4))
		drawHLine(img, int(plotL), int(plotR), y, gridColor, 1)
		x := int(math.Round(plotL + (plotR-plotL)*float64(i)/4))
		drawVLine(img, x, int(plotT), int(plotB), gridColor, 1)
	}

	// 每个 GPU 的样本序列（保持输入顺序）
	series := make(map[int][]TempSample, len(gpus))
	maxLen := 0
	for _, s := range valid {
		series[s.GPU] = append(series[s.GPU], s)
	}
	for _, list := range series {
		if len(list) > maxLen {
			maxLen = len(list)
		}
	}

	palette := []color.RGBA{
		{R: 31, G: 119, B: 180, A: 255},
		{R: 255, G: 127, B: 14, A: 255},
		{R: 44, G: 160, B: 44, A: 255},
		{R: 214, G: 39, B: 40, A: 255},
		{R: 148, G: 103, B: 189, A: 255},
		{R: 140, G: 86, B: 75, A: 255},
		{R: 227, G: 119, B: 194, A: 255},
		{R: 127, G: 127, B: 127, A: 255},
	}

	xFor := func(i int) float64 {
		if maxLen <= 1 {
			return (plotL + plotR) / 2
		}
		return plotL + (plotR-plotL)*float64(i)/float64(maxLen-1)
	}

	for gi, g := range gpus {
		col := palette[gi%len(palette)]
		list := series[g]
		var px, py float64
		for i, s := range list {
			x := xFor(i)
			y := yFor(s.TempC)
			if i > 0 {
				drawThickLine(img, px, py, x, y, col, 2)
			} else {
				drawDisc(img, x, y, 2, col)
			}
			px, py = x, y
		}
	}

	// 阈值红色虚线
	if threshold > 0 && threshold < 200 {
		ty := int(math.Round(yFor(threshold)))
		dash := color.RGBA{R: 214, G: 39, B: 40, A: 255}
		for x := int(plotL); x < int(plotR); x += 12 {
			end := x + 6
			if end > int(plotR) {
				end = int(plotR)
			}
			drawHLine(img, x, end, ty, dash, 2)
		}
	}

	// 坐标轴边框
	drawRectOutline(img, int(plotL), int(plotT), int(plotR), int(plotB), axis, 2)
	return img
}

func fill(img *image.RGBA, c color.RGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func setPixel(img *image.RGBA, x, y int, c color.RGBA) {
	if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
		return
	}
	img.SetRGBA(x, y, c)
}

func drawHLine(img *image.RGBA, x0, x1, y int, c color.RGBA, thick int) {
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	for x := x0; x <= x1; x++ {
		for t := -thick / 2; t < (thick+1)/2; t++ {
			setPixel(img, x, y+t, c)
		}
	}
}

func drawVLine(img *image.RGBA, x, y0, y1 int, c color.RGBA, thick int) {
	if y1 < y0 {
		y0, y1 = y1, y0
	}
	for y := y0; y <= y1; y++ {
		for t := -thick / 2; t < (thick+1)/2; t++ {
			setPixel(img, x+t, y, c)
		}
	}
}

func drawRectOutline(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA, thick int) {
	drawHLine(img, x0, x1, y0, c, thick)
	drawHLine(img, x0, x1, y1, c, thick)
	drawVLine(img, x0, y0, y1, c, thick)
	drawVLine(img, x1, y0, y1, c, thick)
}

func drawDisc(img *image.RGBA, cx, cy float64, r int, c color.RGBA) {
	icx, icy := int(math.Round(cx)), int(math.Round(cy))
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				setPixel(img, icx+dx, icy+dy, c)
			}
		}
	}
}

// drawThickLine 以 x 步进插值方式绘制粗线（避免外部依赖）。
func drawThickLine(img *image.RGBA, x0, y0, x1, y1 float64, c color.RGBA, thick int) {
	dx := x1 - x0
	dy := y1 - y0
	steps := int(math.Ceil(math.Max(math.Abs(dx), math.Abs(dy))))
	if steps < 1 {
		steps = 1
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := x0 + dx*t
		y := y0 + dy*t
		ix, iy := int(math.Round(x)), int(math.Round(y))
		for oy := -thick / 2; oy < (thick+1)/2; oy++ {
			for ox := -thick / 2; ox < (thick+1)/2; ox++ {
				setPixel(img, ix+ox, iy+oy, c)
			}
		}
	}
}
