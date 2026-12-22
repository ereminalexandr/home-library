package media

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // регистрирует разбор PNG для image.Decode

	"github.com/home/library/internal/platform"
)

const (
	fullSide  = 1600       // большая сторона фото, пикселей: хватает, чтобы прочитать мелкий текст
	thumbSide = 480        // превью: обложка в карточке 176 точек, на экранах 3x это 528 пикселей
	maxPixels = 16_000_000 // маленький файл может развернуться в огромную картинку и съесть память
)

// prepare проверяет картинку и делает из неё два JPEG: фото и превью.
// Фото всегда кодируем заново: так в хранилище не попадёт файл, который только
// притворяется картинкой, и исчезают метаданные (iPhone пишет в них координаты съёмки).
func prepare(raw []byte) (full, thumb []byte, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, platform.NewError(400, "bad_image", "это не фотография: нужен JPEG или PNG")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return nil, nil, platform.NewError(400, "image_too_big", "слишком большая картинка: максимум 16 мегапикселей")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, platform.NewError(400, "bad_image", "файл повреждён, картинка не читается")
	}
	// Белая подложка — для PNG с прозрачностью: в JPEG прозрачности нет.
	rgba := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(rgba, rgba.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Over)

	big := shrink(rgba, fullSide)
	if full, err = encode(big, 85); err != nil {
		return nil, nil, err
	}
	thumb, err = encode(shrink(big, thumbSide), 80)
	return full, thumb, err
}

func encode(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	return buf.Bytes(), err
}

// shrink уменьшает картинку, чтобы большая сторона стала не больше side.
// Каждый новый пиксель — среднее по квадратику старых: просто и без «лесенок».
// В стандартной библиотеке Go изменения размера нет.
func shrink(src *image.RGBA, side int) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w <= side && h <= side {
		return src
	}
	nw, nh := side, max(1, h*side/w)
	if h > w {
		nw, nh = max(1, w*side/h), side
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		y0, y1 := y*h/nh, (y+1)*h/nh
		for x := range nw {
			x0, x1 := x*w/nw, (x+1)*w/nw
			var r, g, b int
			for sy := y0; sy < y1; sy++ {
				row := src.Pix[sy*src.Stride+x0*4 : sy*src.Stride+x1*4]
				for i := 0; i < len(row); i += 4 {
					r += int(row[i])
					g += int(row[i+1])
					b += int(row[i+2])
				}
			}
			n := (y1 - y0) * (x1 - x0)
			o := y*dst.Stride + x*4
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
	return dst
}
