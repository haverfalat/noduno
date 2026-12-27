package profiles

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"noduno/internal/api/core"
	"noduno/pkg/protocol"
)

func screenshotRoot() string {
	if p := os.Getenv("NODUNO_SCREENSHOTS"); p != "" {
		return p
	}
	return ".local/screenshots"
}

func (s *Handler) ingestApps(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var entries []protocol.AppActivityEntry
	if !core.ReadJSON(c, &entries) {
		return fiber.ErrBadRequest
	}
	for _, e := range entries {
		t, err := time.Parse(time.RFC3339, e.StartedAt)
		if err != nil {
			t = time.Now().UTC()
		}
		logDate := e.LogDate
		if logDate == "" {
			logDate = t.UTC().Format("2006-01-02")
		}
		_ = s.DB.Exec(`insert into app_activity_logs(device_id,app_name,window_title,started_at,duration_s,username,log_date)
 values(?,?,?,?,?,?,?)`, id, e.AppName, e.WindowTitle, t, e.DurationSec, e.Username, logDate).Error
	}
	if len(entries) > 0 {
		s.Changes.Notify()
	}
	return nil
}

func (s *Handler) ingestDisk(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var entries []protocol.DiskActivityEntry
	if !core.ReadJSON(c, &entries) {
		return fiber.ErrBadRequest
	}
	for _, e := range entries {
		switch e.EventType {
		case "created", "modified", "moved", "renamed", "deleted":
		default:
			continue
		}
		t, err := time.Parse(time.RFC3339, e.EventTime)
		if err != nil {
			t = time.Now().UTC()
		}
		logDate := e.LogDate
		if logDate == "" {
			logDate = t.UTC().Format("2006-01-02")
		}
		_ = s.DB.Exec(`insert into disk_activity_logs(device_id,event_time,event_type,username,path1,path2,log_date)
 values(?,?,?,?,?,?,?)`, id, t, e.EventType, e.Username, e.Path1, e.Path2, logDate).Error
	}
	if len(entries) > 0 {
		s.Changes.Notify()
	}
	return nil
}

func (s *Handler) ingestScreenshot(c fiber.Ctx) error {
	id, err := s.DeviceByDigest(c)
	if err != nil {
		return err
	}
	var up protocol.ScreenshotUpload
	if !core.ReadJSON(c, &up) || len(up.ImageJPEG) == 0 {
		return fiber.ErrBadRequest
	}
	if len(up.ImageJPEG) > 10<<20 {
		return fiber.NewError(fiber.StatusRequestEntityTooLarge, "screenshot exceeds 10 MiB limit")
	}
	t, err := time.Parse(time.RFC3339, up.CapturedAt)
	if err != nil {
		t = time.Now().UTC()
	}
	// Skip writing duplicate consecutive frames with identical content hash.
	sum := sha256.Sum256(up.ImageJPEG)
	sumHex := hex.EncodeToString(sum[:])
	var prevPath string
	_ = s.DB.Raw("select file_path from screenshot_logs where device_id=? order by id desc limit 1", id).Scan(&prevPath).Error
	if prevPath != "" {
		if prevBytes, err := os.ReadFile(prevPath); err == nil && len(prevBytes) == len(up.ImageJPEG) {
			prevSum := sha256.Sum256(prevBytes)
			if hex.EncodeToString(prevSum[:]) == sumHex {
				return nil
			}
		}
	}

	logDate := t.UTC().Format("2006-01-02")
	dir := filepath.Join(screenshotRoot(), strconv.FormatInt(id, 10), logDate)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fname := fmt.Sprintf("%s-%s.jpg", t.UTC().Format("150405"), protocol.NewID())
	fpath := filepath.Join(dir, fname)
	if err := os.WriteFile(fpath, up.ImageJPEG, 0o600); err != nil {
		return err
	}
	if err := s.DB.Exec(`insert into screenshot_logs(device_id,captured_at,size_bytes,log_date,file_path)
 values(?,?,?,?,?)`, id, t, int64(len(up.ImageJPEG)), logDate, fpath).Error; err != nil {
		return err
	}
	s.Changes.Notify()
	return nil
}

func (s *Handler) checkViewDevice(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return 0, fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.view", "device", strconv.FormatInt(id, 10)).Allowed {
		return 0, fiber.ErrForbidden
	}
	return id, nil
}

func (s *Handler) listAppActivity(c fiber.Ctx) error {
	id, err := s.checkViewDevice(c)
	if err != nil {
		return err
	}
	date := strings.TrimSpace(c.Query("date"))
	if date == "" {
		var groups []protocol.ActivityLogGroup
		err = s.DB.Raw(`select log_date as date, count(*) as count from app_activity_logs
 where device_id=? group by log_date order by log_date desc`, id).Scan(&groups).Error
		return c.JSON(groups)
	}
	var entries []protocol.AppActivityEntry
	err = s.DB.Raw(`select id, app_name, window_title,
 to_char(started_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as started_at,
 duration_s as duration_sec, username, log_date
 from app_activity_logs where device_id=? and log_date=? order by started_at desc limit 2000`, id, date).Scan(&entries).Error
	if err != nil {
		return err
	}
	return c.JSON(entries)
}

func (s *Handler) listDiskActivity(c fiber.Ctx) error {
	id, err := s.checkViewDevice(c)
	if err != nil {
		return err
	}
	date := strings.TrimSpace(c.Query("date"))
	if date == "" {
		var groups []protocol.ActivityLogGroup
		err = s.DB.Raw(`select log_date as date, count(*) as count from disk_activity_logs
 where device_id=? group by log_date order by log_date desc`, id).Scan(&groups).Error
		return c.JSON(groups)
	}
	var entries []protocol.DiskActivityEntry
	err = s.DB.Raw(`select id, to_char(event_time at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as event_time,
 event_type, username, path1, path2, log_date
 from disk_activity_logs where device_id=? and log_date=? order by event_time desc limit 2000`, id, date).Scan(&entries).Error
	if err != nil {
		return err
	}
	return c.JSON(entries)
}

func (s *Handler) listScreenshots(c fiber.Ctx) error {
	id, err := s.checkViewDevice(c)
	if err != nil {
		return err
	}
	date := strings.TrimSpace(c.Query("date"))
	if date == "" {
		var groups []protocol.ActivityLogGroup
		err = s.DB.Raw(`select log_date as date, count(*) as count, coalesce(sum(size_bytes),0) as size
 from screenshot_logs where device_id=? group by log_date order by log_date desc`, id).Scan(&groups).Error
		return c.JSON(groups)
	}
	var entries []protocol.ScreenshotEntry
	err = s.DB.Raw(`select id, to_char(captured_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as captured_at,
 size_bytes, log_date
 from screenshot_logs where device_id=? and log_date=? order by captured_at desc limit 2000`, id, date).Scan(&entries).Error
	if err != nil {
		return err
	}
	return c.JSON(entries)
}

func (s *Handler) screenshotImage(c fiber.Ctx) error {
	id, err := s.checkViewDevice(c)
	if err != nil {
		return err
	}
	shotID, err := strconv.ParseInt(c.Params("shotId"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var fpath string
	if err := s.DB.Raw("select file_path from screenshot_logs where id=? and device_id=?", shotID, id).Scan(&fpath).Error; err != nil || fpath == "" {
		return fiber.ErrNotFound
	}
	contentType := "image/jpeg"
	if f, err := os.Open(fpath); err == nil {
		var head [512]byte
		if n, _ := f.Read(head[:]); n > 0 {
			contentType = http.DetectContentType(head[:n])
		}
		_ = f.Close()
	}
	c.Set("Content-Type", contentType)
	return c.SendFile(fpath)
}

func (s *Handler) deleteScreenshot(c fiber.Ctx) error {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	u := core.Current(c)
	if !u.Admin && !s.EvaluatePermission(u.Username, "devices.manage", "device", strconv.FormatInt(id, 10)).Allowed {
		return fiber.ErrForbidden
	}
	shotID, err := strconv.ParseInt(c.Params("shotId"), 10, 64)
	if err != nil {
		return fiber.ErrBadRequest
	}
	var fpath string
	if err := s.DB.Raw("delete from screenshot_logs where id=? and device_id=? returning file_path", shotID, id).Scan(&fpath).Error; err != nil || fpath == "" {
		return fiber.ErrNotFound
	}
	_ = os.Remove(fpath)
	s.RecordAudit(u.Username, id, "screenshot.delete #"+strconv.FormatInt(shotID, 10), "", "ok", "")
	return nil
}

func (s *Handler) activityTimeline(c fiber.Ctx) error {
	id, err := s.checkViewDevice(c)
	if err != nil {
		return err
	}
	atRaw := strings.TrimSpace(c.Query("at"))
	t, err := time.Parse(time.RFC3339, atRaw)
	if err != nil {
		t, err = time.Parse("2006-01-02 15:04:05", atRaw)
		if err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "invalid timestamp")
		}
	}
	windowSec, _ := strconv.Atoi(c.Query("window", "120"))
	if windowSec < 10 || windowSec > 3600 {
		windowSec = 120
	}
	from := t.Add(-time.Duration(windowSec) * time.Second)
	to := t.Add(time.Duration(windowSec) * time.Second)

	out := protocol.ActivityTimeline{
		At:        t.UTC().Format(time.RFC3339),
		WindowSec: windowSec,
	}
	_ = s.DB.Raw(`select id, app_name, window_title,
 to_char(started_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as started_at,
 duration_s as duration_sec, username, log_date
 from app_activity_logs where device_id=? and started_at between ? and ? order by started_at desc limit 50`, id, from, to).Scan(&out.Apps).Error
	_ = s.DB.Raw(`select id, to_char(event_time at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as event_time,
 event_type, username, path1, path2, log_date
 from disk_activity_logs where device_id=? and event_time between ? and ? order by event_time desc limit 50`, id, from, to).Scan(&out.Disk).Error
	_ = s.DB.Raw(`select id, to_char(captured_at at time zone 'UTC','YYYY-MM-DD HH24:MI:SS') as captured_at,
 size_bytes, log_date
 from screenshot_logs where device_id=? and captured_at between ? and ? order by captured_at desc limit 50`, id, from, to).Scan(&out.Screenshots).Error
	return c.JSON(out)
}
