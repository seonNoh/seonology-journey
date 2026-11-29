//go:build !darwin && !linux

package application

import "image"

func fastJPEG([]byte, image.Config) image.Image { return nil }
