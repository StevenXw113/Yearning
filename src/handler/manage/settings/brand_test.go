package settings

import (
	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
)

func brandTestPNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestBrandSaveValidationAndPersistence(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	oldLogger := model.DefaultLogger
	model.DefaultLogger = yeelogger.DefaultLogger
	t.Cleanup(func() { model.DefaultLogger = oldLogger })
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: new(sql.DB), SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, DryRun: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	previousDB, previousBrand := model.DB(), model.GloBrand.Load()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(previousDB); model.GloBrand.Store(previousBrand) })
	queries, writes := 0, 0
	failRead, failWrite := false, false
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		queries++
		if failRead {
			tx.AddError(errors.New("read failed"))
			return
		}
		*tx.Statement.Dest.(*model.CoreGlobalConfiguration) = model.CoreGlobalConfiguration{ID: 7}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		writes++
		values := tx.Statement.Dest.(map[string]interface{})
		if len(values) != 1 || values["brand"] == nil {
			t.Fatal("brand save modified unrelated settings")
		}
		if failWrite {
			tx.AddError(errors.New("write failed"))
			return
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	e := yee.New()
	e.POST("/brand", SuperSaveBrand)
	for _, tc := range []struct {
		name  string
		brand model.Brand
		valid bool
	}{
		{"trim", model.Brand{ProductName: "  品牌验收  ", LoginDescription: "  description  "}, true},
		{"empty", model.Brand{ProductName: " "}, false},
		{"long name", model.Brand{ProductName: strings.Repeat("中", 65)}, false},
		{"unicode boundary", model.Brand{ProductName: strings.Repeat("中", 64)}, true},
		{"control", model.Brand{ProductName: "a\x00b"}, false},
		{"long description", model.Brand{ProductName: "ok", LoginDescription: strings.Repeat("中", 257)}, false},
		{"invalid logo", model.Brand{ProductName: "ok", Logo: "data:image/png;base64,ZmFrZQ=="}, false},
		{"database read failure", model.Brand{ProductName: "new"}, false},
		{"database write failure", model.Brand{ProductName: "new"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			queries, writes = 0, 0
			failRead = tc.name == "database read failure"
			failWrite = tc.name == "database write failure"
			before := &model.Brand{ProductName: "before"}
			model.GloBrand.Store(before)
			body, _ := json.Marshal(tc.brand)
			req := httptest.NewRequest("POST", "/brand", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			var reply struct {
				Code    int         `json:"code"`
				Payload model.Brand `json:"payload"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatal(err)
			}
			if (reply.Code == 1200) != tc.valid {
				t.Fatalf("unexpected result: %s", rec.Body.String())
			}
			if tc.valid {
				if writes != 1 || queries != 1 || *model.GloBrand.Load() != reply.Payload || reply.Payload.ProductName != strings.TrimSpace(tc.brand.ProductName) {
					t.Fatal("saved brand/cache mismatch")
				}
			} else if *model.GloBrand.Load() != *before {
				t.Fatal("failed save changed public cache")
			}
			if !tc.valid && !failRead && !failWrite && (queries != 0 || writes != 0) {
				t.Fatal("invalid input reached database")
			}
		})
	}
}

func brandTestICO(payload []byte) []byte {
	data := make([]byte, 22)
	binary.LittleEndian.PutUint16(data[2:4], 1)
	binary.LittleEndian.PutUint16(data[4:6], 1)
	data[6], data[7] = 16, 16
	binary.LittleEndian.PutUint16(data[10:12], 1)
	binary.LittleEndian.PutUint16(data[12:14], 32)
	binary.LittleEndian.PutUint32(data[14:18], uint32(len(payload)))
	binary.LittleEndian.PutUint32(data[18:22], 22)
	return append(data, payload...)
}

func TestBrandImages(t *testing.T) {
	pngData := brandTestPNG(t, 16)
	dib := make([]byte, 40+16*16*4)
	binary.LittleEndian.PutUint32(dib[:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], 16)
	binary.LittleEndian.PutUint32(dib[8:12], 32)
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	uri := func(mime string, data []byte) string {
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	for _, tc := range []struct {
		name, value    string
		favicon, valid bool
	}{
		{"default logo", "", false, true},
		{"PNG logo", uri("image/png", pngData), false, true},
		{"JPEG logo", uri("image/jpeg", jpg.Bytes()), false, true},
		{"PNG favicon", uri("image/png", pngData), true, true},
		{"ICO favicon", uri("image/x-icon", brandTestICO(pngData)), true, true},
		{"ICO alternate MIME", uri("image/vnd.microsoft.icon", brandTestICO(pngData)), true, true},
		{"DIB ICO favicon", uri("image/x-icon", brandTestICO(dib)), true, true},
		{"truncated DIB ICO", uri("image/x-icon", brandTestICO(dib[:40])), true, false},
		{"JPEG favicon", uri("image/jpeg", jpg.Bytes()), true, false},
		{"ICO logo", uri("image/x-icon", brandTestICO(pngData)), false, false},
		{"wrong MIME", uri("image/jpeg", pngData), false, false},
		{"truncated PNG", uri("image/png", pngData[:33]), false, false},
		{"fake ICO", uri("image/x-icon", brandTestICO([]byte("not an image"))), true, false},
		{"truncated ICO payload", uri("image/x-icon", brandTestICO(pngData[:33])), true, false},
		{"SVG", uri("image/svg+xml", []byte("<svg/>")), false, false},
		{"remote URL", "https://example.test/logo.png", false, false},
		{"empty encoded data", "data:image/png;base64,", false, false},
		{"bad base64", "data:image/png;base64,!", false, false},
		{"large logo", uri("image/png", make([]byte, 256*1024+1)), false, false},
		{"large favicon", uri("image/png", make([]byte, 64*1024+1)), true, false},
		{"oversized dimension", uri("image/png", brandTestPNG(t, 513)), true, false},
		{"malformed prefix", strings.ToUpper(uri("image/png", pngData)), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateBrandImage(tc.value, tc.favicon); (err == nil) != tc.valid {
				t.Fatalf("accepted=%v want=%v: %v", err == nil, tc.valid, err)
			}
		})
	}
}
