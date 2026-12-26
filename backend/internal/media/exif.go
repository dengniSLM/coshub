package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

// PhotoExif 描述从原片图像头部提取出的相机拍摄 EXIF 参数
type PhotoExif struct {
	HasExif          bool   `json:"hasExif"`
	CameraMake       string `json:"cameraMake,omitempty"`
	CameraModel      string `json:"cameraModel,omitempty"`
	LensModel        string `json:"lensModel,omitempty"`
	Software         string `json:"software,omitempty"`
	FocalLength      string `json:"focalLength,omitempty"`
	FocalLength35mm  string `json:"focalLength35mm,omitempty"`
	Aperture         string `json:"aperture,omitempty"`
	ShutterSpeed     string `json:"shutterSpeed,omitempty"`
	ISO              int    `json:"iso,omitempty"`
	ExposureBias     string `json:"exposureBias,omitempty"`
	DateTimeOriginal string `json:"dateTimeOriginal,omitempty"`
	ColorSpace       string `json:"colorSpace,omitempty"`
	Flash            string `json:"flash,omitempty"`
}

const (
	tagMake                uint16 = 0x010F
	tagModel               uint16 = 0x0110
	tagSoftware            uint16 = 0x0131
	tagDateTime            uint16 = 0x0132
	tagExifIFDPointer      uint16 = 0x8769
	tagExposureTime        uint16 = 0x829A
	tagFNumber             uint16 = 0x829D
	tagISOSpeedRatings     uint16 = 0x8827
	tagDateTimeOriginal    uint16 = 0x9003
	tagExposureBiasValue   uint16 = 0x9204
	tagFlash               uint16 = 0x9209
	tagFocalLength         uint16 = 0x920A
	tagColorSpace          uint16 = 0xA001
	tagFocalLengthIn35mm   uint16 = 0xA405
	tagLensModel           uint16 = 0xA434
)

// ReadImageExif 仅读取图像文件头部字节块，零外部依赖极速解析 JPEG/TIFF EXIF 拍摄元数据
func ReadImageExif(absPath string) PhotoExif {
	f, err := os.Open(absPath)
	if err != nil {
		return PhotoExif{}
	}
	defer f.Close()

	// EXIF APP1 段位于文件头部，最多扫描前 256KB 即可覆盖全部相机原片且免读数十 MB 像素体
	head := make([]byte, 256*1024)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return PhotoExif{}
	}
	return ParseExifFromHeaderBytes(head[:n])
}

// ParseExifFromHeaderBytes 从 JPEG 或裸 TIFF 头部字节切片解析 EXIF 字段
func ParseExifFromHeaderBytes(data []byte) PhotoExif {
	tiffData := locateTIFFPayload(data)
	if len(tiffData) < 8 {
		return PhotoExif{}
	}

	var order binary.ByteOrder
	switch string(tiffData[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return PhotoExif{}
	}

	if order.Uint16(tiffData[2:4]) != 0x002A {
		return PhotoExif{}
	}

	ifd0Offset := int(order.Uint32(tiffData[4:8]))
	var out PhotoExif
	var fallbackDateTime string
	exifIFDOffset := 0

	parseIFD(tiffData, order, ifd0Offset, func(tag, typ uint16, count uint32, valBytes []byte) {
		switch tag {
		case tagMake:
			out.CameraMake = cleanExifASCII(readTIFFASCII(tiffData, order, typ, count, valBytes))
		case tagModel:
			out.CameraModel = cleanExifASCII(readTIFFASCII(tiffData, order, typ, count, valBytes))
		case tagSoftware:
			out.Software = cleanExifASCII(readTIFFASCII(tiffData, order, typ, count, valBytes))
		case tagDateTime:
			fallbackDateTime = normalizeExifDateTime(readTIFFASCII(tiffData, order, typ, count, valBytes))
		case tagExifIFDPointer:
			if ptr, ok := readTIFFUint32(order, typ, valBytes); ok {
				exifIFDOffset = int(ptr)
			}
		}
	})

	if exifIFDOffset > 0 && exifIFDOffset < len(tiffData) {
		parseIFD(tiffData, order, exifIFDOffset, func(tag, typ uint16, count uint32, valBytes []byte) {
			switch tag {
			case tagLensModel:
				out.LensModel = cleanExifASCII(readTIFFASCII(tiffData, order, typ, count, valBytes))
			case tagDateTimeOriginal:
				out.DateTimeOriginal = normalizeExifDateTime(readTIFFASCII(tiffData, order, typ, count, valBytes))
			case tagISOSpeedRatings:
				if iso, ok := readTIFFUint32(order, typ, valBytes); ok && iso > 0 && iso < 10_000_000 {
					out.ISO = int(iso)
				}
			case tagFNumber:
				if num, den, ok := readTIFFRational(tiffData, order, typ, valBytes); ok && den > 0 && num > 0 {
					val := float64(num) / float64(den)
					out.Aperture = fmt.Sprintf("f/%.1f", val)
				}
			case tagExposureTime:
				if num, den, ok := readTIFFRational(tiffData, order, typ, valBytes); ok && den > 0 && num > 0 {
					out.ShutterSpeed = formatShutterSpeed(num, den)
				}
			case tagFocalLength:
				if num, den, ok := readTIFFRational(tiffData, order, typ, valBytes); ok && den > 0 && num > 0 {
					val := float64(num) / float64(den)
					if math.Abs(val-math.Round(val)) < 0.05 {
						out.FocalLength = fmt.Sprintf("%.0f mm", math.Round(val))
					} else {
						out.FocalLength = fmt.Sprintf("%.1f mm", val)
					}
				}
			case tagFocalLengthIn35mm:
				if fl35, ok := readTIFFUint32(order, typ, valBytes); ok && fl35 > 0 && fl35 < 2000 {
					out.FocalLength35mm = fmt.Sprintf("%d mm", fl35)
				}
			case tagExposureBiasValue:
				if snum, sden, ok := readTIFFSignedRational(tiffData, order, typ, valBytes); ok && sden != 0 {
					ev := float64(snum) / float64(sden)
					if math.Abs(ev) < 0.02 {
						out.ExposureBias = "0 EV"
					} else {
						out.ExposureBias = fmt.Sprintf("%+.1f EV", ev)
					}
				}
			case tagColorSpace:
				if cs, ok := readTIFFUint32(order, typ, valBytes); ok {
					switch cs {
					case 1:
						out.ColorSpace = "sRGB"
					case 2:
						out.ColorSpace = "Adobe RGB"
					case 0xFFFF:
						out.ColorSpace = "Uncalibrated / Wide Gamut"
					}
				}
			case tagFlash:
				if fl, ok := readTIFFUint32(order, typ, valBytes); ok {
					if fl&0x01 != 0 {
						out.Flash = "已闪光"
					} else {
						out.Flash = "未闪光"
					}
				}
			}
		})
	}

	if out.DateTimeOriginal == "" && fallbackDateTime != "" {
		out.DateTimeOriginal = fallbackDateTime
	}

	// 若机身型号中已包含品牌前缀（如 "Canon EOS R5"），去重避免前端重复拼接 "Canon Canon EOS R5"
	if out.CameraMake != "" && out.CameraModel != "" {
		if strings.HasPrefix(strings.ToLower(out.CameraModel), strings.ToLower(out.CameraMake)) {
			out.CameraMake = ""
		}
	}

	out.HasExif = out.CameraMake != "" ||
		out.CameraModel != "" ||
		out.LensModel != "" ||
		out.Aperture != "" ||
		out.ShutterSpeed != "" ||
		out.ISO > 0 ||
		out.FocalLength != "" ||
		out.DateTimeOriginal != "" ||
		out.Software != ""

	return out
}

func locateTIFFPayload(data []byte) []byte {
	if len(data) < 4 {
		return nil
	}
	// 直接 TIFF 头部
	if (bytes.HasPrefix(data, []byte("II\x2A\x00")) || bytes.HasPrefix(data, []byte("MM\x00\x2A"))) && len(data) >= 8 {
		return data
	}
	// JPEG SOI (FF D8) 扫描 APP1 (FF E1) 段
	if data[0] != 0xFF || data[1] != 0xD8 {
		return nil
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		// 跳过连续 0xFF 填充字节
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			break
		}
		marker := data[pos]
		pos++
		// SOS (0xDA) 或 EOI (0xD9) 标志图像压缩流开始，停止扫描头部
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 {
			break
		}
		segStart := pos + 2
		segEnd := pos + segLen
		if segEnd > len(data) {
			segEnd = len(data)
		}
		if marker == 0xE1 && segEnd-segStart > 6 {
			payload := data[segStart:segEnd]
			if bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
				return payload[6:]
			}
		}
		pos += segLen
	}
	return nil
}

func parseIFD(tiff []byte, order binary.ByteOrder, offset int, visit func(tag, typ uint16, count uint32, valBytes []byte)) {
	if offset < 0 || offset+2 > len(tiff) {
		return
	}
	entryCount := int(order.Uint16(tiff[offset : offset+2]))
	if entryCount <= 0 || entryCount > 512 {
		return
	}
	cursor := offset + 2
	for i := 0; i < entryCount; i++ {
		if cursor+12 > len(tiff) {
			return
		}
		tag := order.Uint16(tiff[cursor : cursor+2])
		typ := order.Uint16(tiff[cursor+2 : cursor+4])
		cnt := order.Uint32(tiff[cursor+4 : cursor+8])
		val := tiff[cursor+8 : cursor+12]
		visit(tag, typ, cnt, val)
		cursor += 12
	}
}

func readTIFFASCII(tiff []byte, order binary.ByteOrder, typ uint16, count uint32, valBytes []byte) string {
	if typ != 2 || count == 0 || count > 4096 {
		return ""
	}
	var raw []byte
	if count <= 4 {
		raw = valBytes[:count]
	} else {
		off := int(order.Uint32(valBytes))
		end := off + int(count)
		if off < 0 || end > len(tiff) {
			return ""
		}
		raw = tiff[off:end]
	}
	if idx := bytes.IndexByte(raw, 0); idx >= 0 {
		raw = raw[:idx]
	}
	return string(raw)
}

func readTIFFUint32(order binary.ByteOrder, typ uint16, valBytes []byte) (uint32, bool) {
	if len(valBytes) < 4 {
		return 0, false
	}
	switch typ {
	case 3: // SHORT (uint16)
		return uint32(order.Uint16(valBytes[:2])), true
	case 4: // LONG (uint32)
		return order.Uint32(valBytes[:4]), true
	default:
		return 0, false
	}
}

func readTIFFRational(tiff []byte, order binary.ByteOrder, typ uint16, valBytes []byte) (uint32, uint32, bool) {
	if typ != 5 || len(valBytes) < 4 {
		return 0, 0, false
	}
	off := int(order.Uint32(valBytes))
	if off < 0 || off+8 > len(tiff) {
		return 0, 0, false
	}
	return order.Uint32(tiff[off : off+4]), order.Uint32(tiff[off+4 : off+8]), true
}

func readTIFFSignedRational(tiff []byte, order binary.ByteOrder, typ uint16, valBytes []byte) (int32, int32, bool) {
	if typ != 10 || len(valBytes) < 4 {
		return 0, 0, false
	}
	off := int(order.Uint32(valBytes))
	if off < 0 || off+8 > len(tiff) {
		return 0, 0, false
	}
	return int32(order.Uint32(tiff[off : off+4])), int32(order.Uint32(tiff[off+4 : off+8])), true
}

func formatShutterSpeed(num, den uint32) string {
	val := float64(num) / float64(den)
	if val <= 0 {
		return ""
	}
	if val >= 1.0 {
		if math.Abs(val-math.Round(val)) < 0.05 {
			return fmt.Sprintf("%.0f s", math.Round(val))
		}
		return fmt.Sprintf("%.1f s", val)
	}
	recip := math.Round(1.0 / val)
	if recip >= 2 {
		return fmt.Sprintf("1/%.0f s", recip)
	}
	return fmt.Sprintf("%.2f s", val)
}

func cleanExifASCII(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 0x7F {
			return -1
		}
		return r
	}, s))
}

func normalizeExifDateTime(s string) string {
	trimmed := cleanExifASCII(s)
	// EXIF 标准日期格式为 "2024:08:15 16:42:10"，将前两个冒号规范化为连字符
	if len(trimmed) >= 10 && trimmed[4] == ':' && trimmed[7] == ':' {
		return trimmed[:4] + "-" + trimmed[5:7] + "-" + trimmed[8:]
	}
	return trimmed
}
