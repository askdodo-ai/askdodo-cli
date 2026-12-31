package speech

import "encoding/binary"

// Structural checks reject error bodies, mismatched codecs and detectable truncation.
// Streaming headers cannot establish expected duration or perceptual quality.
func validAudio(audio []byte, format string) bool {
	switch format {
	case "wav":
		return validWAV(audio)
	case "mp3":
		return validMP3(audio)
	case "flac":
		return validFLAC(audio)
	}
	return false
}

func validWAV(audio []byte) bool {
	if len(audio) < 44 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return false
	}
	riff := binary.LittleEndian.Uint32(audio[4:8])
	if riff != 0 && riff != 0xffffffff && uint64(riff)+8 != uint64(len(audio)) {
		return false
	}
	format, data := false, false
	var alignment uint16
	for offset := 12; offset < len(audio); {
		if len(audio)-offset < 8 {
			return false
		}
		kind := string(audio[offset : offset+4])
		size := uint64(binary.LittleEndian.Uint32(audio[offset+4 : offset+8]))
		streamed := kind == "data" && (size == 0 || size == 0xffffffff)
		if streamed {
			size = uint64(len(audio) - offset - 8)
		}
		end := uint64(offset) + 8 + size
		if end > uint64(len(audio)) {
			return false
		}
		switch kind {
		case "fmt ":
			if format || size < 16 {
				return false
			}
			chunk := audio[offset+8 : int(end)]
			codec := binary.LittleEndian.Uint16(chunk[:2])
			channels := binary.LittleEndian.Uint16(chunk[2:4])
			rate := binary.LittleEndian.Uint32(chunk[4:8])
			alignment = binary.LittleEndian.Uint16(chunk[12:14])
			if (codec != 1 && codec != 3 && codec != 0xfffe) || channels < 1 || channels > 8 || rate < 8000 || rate > 384000 || alignment == 0 || binary.LittleEndian.Uint16(chunk[14:16]) == 0 {
				return false
			}
			format = true
		case "data":
			if !format || data || size == 0 || size%uint64(alignment) != 0 {
				return false
			}
			data = true
		}
		if size%2 != 0 && !streamed {
			end++
		}
		if end > uint64(len(audio)) {
			return false
		}
		offset = int(end)
	}
	return format && data
}

func validMP3(audio []byte) bool {
	offset := 0
	if len(audio) >= 10 && string(audio[:3]) == "ID3" {
		if audio[3] < 2 || audio[3] > 4 || audio[4] == 0xff {
			return false
		}
		size := 0
		for _, value := range audio[6:10] {
			if value&0x80 != 0 {
				return false
			}
			size = (size << 7) | int(value)
		}
		offset = 10 + size
		if audio[3] == 4 && audio[5]&0x10 != 0 {
			offset += 10
		}
		if offset > len(audio) {
			return false
		}
	}
	frames := 0
	for offset < len(audio) {
		if len(audio)-offset == 128 && string(audio[offset:offset+3]) == "TAG" {
			offset += 128
			break
		}
		if len(audio)-offset < 4 {
			return false
		}
		size := mp3FrameLength(audio[offset : offset+4])
		if size == 0 || size > len(audio)-offset {
			return false
		}
		offset += size
		frames++
	}
	return offset == len(audio) && frames > 0
}

func mp3FrameLength(header []byte) int {
	if header[0] != 0xff || header[1]&0xe0 != 0xe0 || header[1]&0x06 != 0x02 {
		return 0
	}
	version := (header[1] >> 3) & 3
	bitrateIndex := (header[2] >> 4) & 15
	rateIndex := (header[2] >> 2) & 3
	if version == 1 || bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 || header[3]&3 == 2 {
		return 0
	}
	rates := [3]int{44100, 48000, 32000}
	bitrate := [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	coefficient := 144
	rate := rates[rateIndex]
	if version != 3 {
		bitrate = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
		coefficient = 72
		rate /= 2
		if version == 0 {
			rate /= 2
		}
	}
	return coefficient*bitrate[bitrateIndex]*1000/rate + int((header[2]>>1)&1)
}

func validFLAC(audio []byte) bool {
	if len(audio) < 42 || string(audio[:4]) != "fLaC" {
		return false
	}
	offset, blocks := 4, 0
	for {
		if len(audio)-offset < 4 {
			return false
		}
		kind := audio[offset] & 0x7f
		last := audio[offset]&0x80 != 0
		size := int(audio[offset+1])<<16 | int(audio[offset+2])<<8 | int(audio[offset+3])
		offset += 4
		if size > len(audio)-offset || kind == 127 {
			return false
		}
		if blocks == 0 {
			if kind != 0 || size != 34 {
				return false
			}
			info := audio[offset : offset+size]
			packed := binary.BigEndian.Uint64(info[10:18])
			if packed>>44 == 0 || binary.BigEndian.Uint16(info[:2]) < 16 {
				return false
			}
		} else if kind == 0 {
			return false
		}
		offset += size
		blocks++
		if last {
			break
		}
	}
	// FLAC's final frame is not indexed; require a complete stream header and
	// at least a frame sync. Full decoding/listening remains a delivery check.
	return len(audio)-offset >= 4 && audio[offset] == 0xff && audio[offset+1]&0xfe == 0xf8
}
