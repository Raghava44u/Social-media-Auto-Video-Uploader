package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/bits"
	"os"
)

// ComputeFileSHA256 streams a video file to compute its exact SHA-256 content hash.
func ComputeFileSHA256(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ComputeDHash64 computes a 64-bit perceptual difference hash (dHash) from an image file.
// Used as Layer 3 duplicate detection to catch re-encoded or slightly modified copies.
func ComputeDHash64(img image.Image) uint64 {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return 0
	}

	// Sample a 9x8 grid of luma values
	var grid [8][9]uint32
	for y := 0; y < 8; y++ {
		sy := bounds.Min.Y + (y*h)/8
		for x := 0; x < 9; x++ {
			sx := bounds.Min.X + (x*w)/9
			r, g, b, _ := img.At(sx, sy).RGBA()
			luma := (299*r + 587*g + 114*b) / 1000
			grid[y][x] = luma
		}
	}

	var hash uint64
	var bit uint
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			if grid[y][x] > grid[y][x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return hash
}

// HammingDistance64 returns the number of differing bits between two 64-bit perceptual hashes.
func HammingDistance64(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

// IsNearDuplicate returns true when two perceptual hashes are within the similarity threshold (<= 6 bits).
func IsNearDuplicate(a, b uint64) bool {
	return HammingDistance64(a, b) <= 6
}
