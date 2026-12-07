package settings

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/cookieY/yee"
)

// Keep the database write and the cached snapshot in the same save order.
var brandSaveMu sync.Mutex

func SuperSaveBrand(c yee.Context) error {
	var brand model.Brand
	if err := c.Bind(&brand); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	brand.ProductName = strings.TrimSpace(brand.ProductName)
	brand.LoginDescription = strings.TrimSpace(brand.LoginDescription)
	if brand.ProductName == "" || utf8.RuneCountInString(brand.ProductName) > 64 ||
		strings.ContainsFunc(brand.ProductName, unicode.IsControl) ||
		utf8.RuneCountInString(brand.LoginDescription) > 256 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("产品名须为 1–64 个字符且不能含控制字符，登录页描述最多 256 个字符 / Product name must contain 1–64 characters without control characters; login description allows up to 256 characters"))
	}
	if err := validateBrandImage(brand.Logo, false); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(fmt.Sprintf("Logo: %v", err)))
	}
	if err := validateBrandImage(brand.Favicon, true); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(fmt.Sprintf("Favicon: %v", err)))
	}
	encoded, err := json.Marshal(brand)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	brandSaveMu.Lock()
	defer brandSaveMu.Unlock()
	var configuration model.CoreGlobalConfiguration
	if err := model.DB().Select("id").First(&configuration).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if err := model.DB().Model(&configuration).Update("brand", model.JSON(encoded)).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	model.GloBrand.Store(&brand)
	return c.JSON(http.StatusOK, common.SuccessPayload(brand))
}

func validateBrandImage(value string, favicon bool) error {
	if value == "" {
		return nil
	}
	limit := 256 * 1024
	if favicon {
		limit = 64 * 1024
	}
	prefix, encoded, found := strings.Cut(value, ",")
	if !found || len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return errors.New("图片过大或格式无效 / Image is too large or invalid")
	}
	expected := ""
	switch prefix {
	case "data:image/png;base64":
		expected = "png"
	case "data:image/jpeg;base64":
		if !favicon {
			expected = "jpeg"
		}
	case "data:image/x-icon;base64", "data:image/vnd.microsoft.icon;base64":
		if favicon {
			expected = "ico"
		}
	}
	if expected == "" {
		return errors.New("Logo 支持 PNG/JPG，Favicon 支持 PNG/ICO / Logo supports PNG/JPG; favicon supports PNG/ICO")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > limit {
		return errors.New("图片数据无效 / Invalid image data")
	}
	if expected == "ico" {
		// ICO entries must point to complete images within the uploaded file.
		if len(data) < 6 || binary.LittleEndian.Uint16(data[:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
			return errors.New("ICO 文件无效 / Invalid ICO file")
		}
		count := int(binary.LittleEndian.Uint16(data[4:6]))
		if count == 0 || 6+16*count > len(data) {
			return errors.New("ICO 目录无效 / Invalid ICO directory")
		}
		for i := 0; i < count; i++ {
			entry := data[6+16*i : 6+16*(i+1)]
			size := uint64(binary.LittleEndian.Uint32(entry[8:12]))
			offset := uint64(binary.LittleEndian.Uint32(entry[12:16]))
			if size == 0 || offset < uint64(6+16*count) || offset+size > uint64(len(data)) {
				return errors.New("ICO 图片不完整 / Incomplete ICO image")
			}
			if err := validateICOImage(data[offset:offset+size], entry); err != nil {
				return err
			}
		}
		return nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	maxDimension := 2048
	if favicon {
		maxDimension = 512
	}
	if err != nil || format != expected || config.Width < 1 || config.Height < 1 || config.Width > maxDimension || config.Height > maxDimension {
		return fmt.Errorf("图片无效或边长超过 %d 像素 / Invalid image or dimension exceeds %d pixels", maxDimension, maxDimension)
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return errors.New("图片内容损坏 / Corrupt image content")
	}
	return nil
}

func validateICOImage(data, entry []byte) error {
	invalid := errors.New("ICO 图片内容无效 / Invalid ICO image content")
	width, height := int(entry[0]), int(entry[1])
	if width == 0 {
		width = 256
	}
	if height == 0 {
		height = 256
	}
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "png" || config.Width != width || config.Height != height {
			return invalid
		}
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			return invalid
		}
		return nil
	}
	// Uncompressed Windows DIB icons contain a color bitmap followed by an AND mask.
	if len(data) < 40 {
		return invalid
	}
	header := uint64(binary.LittleEndian.Uint32(data[:4]))
	if (header != 40 && header != 108 && header != 124) || header > uint64(len(data)) ||
		binary.LittleEndian.Uint32(data[4:8]) != uint32(width) ||
		binary.LittleEndian.Uint32(data[8:12]) != uint32(height*2) ||
		binary.LittleEndian.Uint16(data[12:14]) != 1 {
		return invalid
	}
	bits := uint64(binary.LittleEndian.Uint16(data[14:16]))
	switch bits {
	case 1, 4, 8, 16, 24, 32:
	default:
		return invalid
	}
	compression := binary.LittleEndian.Uint32(data[16:20])
	if compression != 0 && !(compression == 3 && (bits == 16 || bits == 32)) {
		return invalid
	}
	if compression == 3 && header == 40 {
		header += 12
	}
	colors := uint64(binary.LittleEndian.Uint32(data[32:36]))
	if bits <= 8 {
		if colors == 0 {
			colors = 1 << bits
		}
		if colors > 1<<bits {
			return invalid
		}
	}
	pixels := ((uint64(width)*bits + 31) / 32) * 4 * uint64(height)
	mask := ((uint64(width) + 31) / 32) * 4 * uint64(height)
	required := header + colors*4 + pixels
	if bits != 32 {
		required += mask
	}
	if required > uint64(len(data)) {
		return invalid
	}
	return nil
}
