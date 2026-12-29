package app

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	apkMime          = "application/vnd.android.package-archive"
	keptBuildsPerApp = 2
	orphanBuildKept  = 7 * 24 * time.Hour
)

var (
	buildLink    = regexp.MustCompile(`/files/([0-9a-fA-F-]{36})/([A-Za-z0-9][A-Za-z0-9._-]*)\.apk`)
	buildVersion = regexp.MustCompile(`^(.+?)-v?(\d+(?:\.\d+)*)$`)
)

type build struct {
	id      uuid.UUID
	app     string
	version []int
	created time.Time
}

func (a *App) dropOldBuilds(ctx context.Context, now time.Time) int {
	stale, err := a.staleBuilds(ctx, now)
	if err != nil {
		a.Log.Error("старые сборки приложений", zap.Error(err))
		return 0
	}
	if len(stale) == 0 {
		return 0
	}
	res := a.DB.WithContext(ctx).Where("id IN ? AND mime = ?", stale, apkMime).Delete(&models.Attachment{})
	if res.Error != nil {
		a.Log.Error("удаление старых сборок приложений", zap.Error(res.Error))
		return 0
	}
	return int(res.RowsAffected)
}

func (a *App) staleBuilds(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	var files []models.Attachment
	if err := a.DB.WithContext(ctx).Select("id", "created_at").Where("mime = ?", apkMime).Find(&files).Error; err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, nil
	}
	var messages []models.DialogMessage
	if err := a.DB.WithContext(ctx).Select("content").Where("content LIKE ?", "%.apk%").Find(&messages).Error; err != nil {
		return nil, err
	}
	names := map[uuid.UUID]string{}
	for _, m := range messages {
		for _, link := range buildLink.FindAllStringSubmatch(m.Text(), -1) {
			if id, err := uuid.Parse(link[1]); err == nil {
				names[id] = link[2]
			}
		}
	}
	var stale []uuid.UUID
	apps := map[string][]build{}
	for _, f := range files {
		name, linked := names[f.ID]
		if !linked {
			if now.Sub(f.CreatedAt) > orphanBuildKept {
				stale = append(stale, f.ID)
			}
			continue
		}
		b := build{id: f.ID, app: name, created: f.CreatedAt}
		if parts := buildVersion.FindStringSubmatch(name); parts != nil {
			b.app, b.version = parts[1], versionNumbers(parts[2])
		}
		apps[b.app] = append(apps[b.app], b)
	}
	for _, builds := range apps {
		slices.SortFunc(builds, func(x, y build) int {
			return cmp.Or(slices.Compare(y.version, x.version), y.created.Compare(x.created))
		})
		kept := 0
		for i, b := range builds {
			superseded := i > 0 && slices.Equal(builds[i-1].version, b.version) && len(b.version) > 0
			if !superseded && kept < keptBuildsPerApp {
				kept++
				continue
			}
			stale = append(stale, b.id)
		}
	}
	return stale, nil
}

func versionNumbers(version string) []int {
	var out []int
	for _, part := range strings.Split(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return out
		}
		out = append(out, n)
	}
	return out
}
