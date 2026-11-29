//go:build darwin || linux

package application

import (
	"image"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

type turboJPEG struct {
	newDecoder func() uintptr
	readHeader func(uintptr, *byte, uintptr, *int32, *int32, *int32, *int32) int32
	decode     func(uintptr, *byte, uintptr, *byte, int32, int32, int32, int32, int32) int32
	destroy    func(uintptr) int32
}

var nativeJPEG = sync.OnceValue(loadTurboJPEG)

func loadTurboJPEG() *turboJPEG {
	libraries := []string{"libturbojpeg.so.0"}
	if runtime.GOOS == "darwin" {
		libraries = []string{
			"libturbojpeg.0.dylib",
			"/opt/homebrew/lib/libturbojpeg.0.dylib",
			"/usr/local/lib/libturbojpeg.0.dylib",
		}
	}
	for _, name := range libraries {
		handle, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			continue
		}
		driver := new(turboJPEG)
		symbols := []struct {
			name   string
			target any
		}{
			{"tjInitDecompress", &driver.newDecoder},
			{"tjDecompressHeader3", &driver.readHeader},
			{"tjDecompress2", &driver.decode},
			{"tjDestroy", &driver.destroy},
		}
		for _, symbol := range symbols {
			address, err := purego.Dlsym(handle, symbol.name)
			if err != nil {
				break
			}
			purego.RegisterFunc(symbol.target, address)
		}
		if driver.destroy != nil {
			return driver
		}
		_ = purego.Dlclose(handle)
	}
	return nil
}

func fastJPEG(data []byte, config image.Config) image.Image {
	driver := nativeJPEG()
	if driver == nil || len(data) == 0 {
		return nil
	}
	decoder := driver.newDecoder()
	if decoder == 0 {
		return nil
	}
	defer func() { _ = driver.destroy(decoder) }()
	var width, height, subsampling, colorspace int32
	if driver.readHeader(decoder, &data[0], uintptr(len(data)), &width, &height, &subsampling, &colorspace) != 0 ||
		int(width) != config.Width || int(height) != config.Height {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(width), int(height)))
	const rgbaPixelFormat = 7
	if driver.decode(decoder, &data[0], uintptr(len(data)), &img.Pix[0], width, int32(img.Stride), height, rgbaPixelFormat, 0) != 0 {
		return nil
	}
	return img
}
