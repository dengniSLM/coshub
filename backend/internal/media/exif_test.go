package media

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestParseExifFromJPEGHeaderBytes(t *testing.T) {
	// 构造真实 Little-Endian TIFF EXIF 载荷并封装进 JPEG APP1 (FF E1) 段
	var tiff bytes.Buffer
	order := binary.LittleEndian

	// TIFF Header: "II" + 0x002A + IFD0 offset (8)
	tiff.WriteString("II")
	_ = binary.Write(&tiff, order, uint16(0x002A))
	_ = binary.Write(&tiff, order, uint32(8))

	// IFD0: 3 entries (Make, Model, ExifIFDPointer) -> 2 + 3*12 + 4 = 42 bytes (offset 8..50)
	_ = binary.Write(&tiff, order, uint16(3))

	makeStr := "SONY\x00"       // 5 bytes at offset 50
	modelStr := "ILCE-7RM5\x00" // 10 bytes at offset 55
	// ExifIFD starts at offset 66

	// Entry 1: Make (0x010F), ASCII (2), count 5, offset 50
	_ = binary.Write(&tiff, order, tagMake)
	_ = binary.Write(&tiff, order, uint16(2))
	_ = binary.Write(&tiff, order, uint32(len(makeStr)))
	_ = binary.Write(&tiff, order, uint32(50))

	// Entry 2: Model (0x0110), ASCII (2), count 10, offset 55
	_ = binary.Write(&tiff, order, tagModel)
	_ = binary.Write(&tiff, order, uint16(2))
	_ = binary.Write(&tiff, order, uint32(len(modelStr)))
	_ = binary.Write(&tiff, order, uint32(55))

	// Entry 3: ExifIFDPointer (0x8769), LONG (4), count 1, value 66
	_ = binary.Write(&tiff, order, tagExifIFDPointer)
	_ = binary.Write(&tiff, order, uint16(4))
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, uint32(66))

	// Next IFD offset = 0
	_ = binary.Write(&tiff, order, uint32(0))

	// Offset 50..65: Make + Model + 1 pad byte -> 66
	tiff.WriteString(makeStr)
	tiff.WriteString(modelStr)
	tiff.WriteByte(0)

	// Offset 66: ExifIFD with 6 entries -> 2 + 6*12 + 4 = 78 bytes (offset 66..144)
	_ = binary.Write(&tiff, order, uint16(6))

	lensStr := "FE 50mm F1.2 GM\x00"      // 16 bytes at offset 144..160
	dtStr := "2025:05:20 17:30:45\x00"    // 20 bytes at offset 160..180
	// FNumber rational at 180..188 (14 / 10 -> f/1.4)
	// ExposureTime rational at 188..196 (1 / 250 -> 1/250 s)
	// FocalLength rational at 196..204 (50 / 1 -> 50 mm)

	// Exif Entry 1: LensModel
	_ = binary.Write(&tiff, order, tagLensModel)
	_ = binary.Write(&tiff, order, uint16(2))
	_ = binary.Write(&tiff, order, uint32(len(lensStr)))
	_ = binary.Write(&tiff, order, uint32(144))

	// Exif Entry 2: DateTimeOriginal
	_ = binary.Write(&tiff, order, tagDateTimeOriginal)
	_ = binary.Write(&tiff, order, uint16(2))
	_ = binary.Write(&tiff, order, uint32(len(dtStr)))
	_ = binary.Write(&tiff, order, uint32(160))

	// Exif Entry 3: ISO (SHORT = 160)
	_ = binary.Write(&tiff, order, tagISOSpeedRatings)
	_ = binary.Write(&tiff, order, uint16(3))
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, uint16(160))
	_ = binary.Write(&tiff, order, uint16(0))

	// Exif Entry 4: FNumber
	_ = binary.Write(&tiff, order, tagFNumber)
	_ = binary.Write(&tiff, order, uint16(5))
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, uint32(180))

	// Exif Entry 5: ExposureTime
	_ = binary.Write(&tiff, order, tagExposureTime)
	_ = binary.Write(&tiff, order, uint16(5))
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, uint32(188))

	// Exif Entry 6: FocalLength
	_ = binary.Write(&tiff, order, tagFocalLength)
	_ = binary.Write(&tiff, order, uint16(5))
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, uint32(196))

	// Next ExifIFD offset = 0
	_ = binary.Write(&tiff, order, uint32(0))

	// Values heap (offset 144..)
	tiff.WriteString(lensStr)
	tiff.WriteString(dtStr)
	_ = binary.Write(&tiff, order, uint32(14))
	_ = binary.Write(&tiff, order, uint32(10))
	_ = binary.Write(&tiff, order, uint32(1))
	_ = binary.Write(&tiff, order, uint32(250))
	_ = binary.Write(&tiff, order, uint32(50))
	_ = binary.Write(&tiff, order, uint32(1))

	// 封装为 JPEG SOI + APP1
	var jpegBuf bytes.Buffer
	jpegBuf.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	app1Payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	_ = binary.Write(&jpegBuf, binary.BigEndian, uint16(len(app1Payload)+2))
	jpegBuf.Write(app1Payload)
	jpegBuf.Write([]byte{0xFF, 0xD9})

	got := ParseExifFromHeaderBytes(jpegBuf.Bytes())
	if !got.HasExif {
		t.Fatalf("应识别出有效 EXIF 数据")
	}
	if got.CameraMake != "SONY" || got.CameraModel != "ILCE-7RM5" {
		t.Fatalf("相机品牌型号解析错误: %+v", got)
	}
	if got.LensModel != "FE 50mm F1.2 GM" {
		t.Fatalf("镜头解析错误: %+v", got)
	}
	if got.Aperture != "f/1.4" || got.ShutterSpeed != "1/250 s" || got.ISO != 160 || got.FocalLength != "50 mm" {
		t.Fatalf("曝光参数解析错误: %+v", got)
	}
	if got.DateTimeOriginal != "2025-05-20 17:30:45" {
		t.Fatalf("拍摄时间规范化错误: %s", got.DateTimeOriginal)
	}
}
