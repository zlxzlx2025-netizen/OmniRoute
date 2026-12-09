package control

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/zlxzlx2025-netizen/omniroute/internal/httpx"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/config"
)

func (s *Server) registerReleaseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/releases", func(w http.ResponseWriter, r *http.Request) {
		rels := s.store.Current().Releases
		if rels == nil {
			rels = []config.Release{}
		}
		httpx.JSON(w, 200, rels)
	})
	mux.HandleFunc("POST /api/releases", s.createRelease)
	mux.HandleFunc("PUT /api/releases/{id}", s.updateRelease)
	mux.HandleFunc("DELETE /api/releases/{id}", s.deleteRelease)
	mux.HandleFunc("POST /api/releases/{id}/weight", s.setReleaseWeight)
	mux.HandleFunc("POST /api/releases/{id}/pause", s.releaseAction(config.ReleasePaused, "暂停灰度", "warn"))
	mux.HandleFunc("POST /api/releases/{id}/resume", s.releaseAction(config.ReleaseRunning, "恢复灰度", "info"))
	mux.HandleFunc("POST /api/releases/{id}/rollback", s.releaseAction(config.ReleaseRolledBack, "手动回滚灰度", "warn"))
	mux.HandleFunc("POST /api/releases/{id}/promote", s.releaseAction(config.ReleasePromoted, "灰度全量发布", "success"))
}

func (s *Server) mutateRelease(id, comment string, fn func(*config.Release) error) (*config.Snapshot, *config.Release, error) {
	var out config.Release
	snap, err := s.store.Mutate(comment, func(c *config.Snapshot) error {
		for i := range c.Releases {
			if c.Releases[i].ID == id {
				if err := fn(&c.Releases[i]); err != nil {
					return err
				}
				c.Releases[i].UpdatedAt = time.Now()
				out = c.Releases[i]
				return nil
			}
		}
		return fmt.Errorf("灰度发布 %s 不存在", id)
	})
	return snap, &out, err
}

func (s *Server) createRelease(w http.ResponseWriter, r *http.Request) {
	var rel config.Release
	if err := httpx.Decode(r, &rel); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	if rel.Status == "" {
		rel.Status = config.ReleaseRunning
	}
	rel.UpdatedAt = time.Now()
	snap, err := s.store.Mutate("新建灰度："+rel.Name, func(c *config.Snapshot) error {
		for _, x := range c.Releases {
			if x.ID == rel.ID {
				return fmt.Errorf("灰度发布 %s 已存在", rel.ID)
			}
		}
		c.Releases = append(c.Releases, rel)
		return nil
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("release_changed", "info", "新建灰度："+rel.Name, map[string]any{"release": rel.ID, "version": snap.Version})
	httpx.JSON(w, 201, rel)
}

func (s *Server) updateRelease(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var rel config.Release
	if err := httpx.Decode(r, &rel); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	rel.ID = id
	snap, out, err := s.mutateRelease(id, "修改灰度："+rel.Name, func(x *config.Release) error {
		*x = rel
		return nil
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("release_changed", "info", "修改灰度："+out.Name, map[string]any{"release": id, "version": snap.Version})
	httpx.JSON(w, 200, out)
}

func (s *Server) deleteRelease(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	snap, err := s.store.Mutate("删除灰度："+id, func(c *config.Snapshot) error {
		for i := range c.Releases {
			if c.Releases[i].ID == id {
				c.Releases = append(c.Releases[:i], c.Releases[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("灰度发布 %s 不存在", id)
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("release_changed", "warn", "删除灰度："+id, map[string]any{"release": id, "version": snap.Version})
	httpx.JSON(w, 200, map[string]any{"version": snap.Version})
}

func (s *Server) setReleaseWeight(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Weight float64 `json:"weight"`
	}
	if err := httpx.Decode(r, &req); err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	snap, out, err := s.mutateRelease(id, fmt.Sprintf("调整灰度比例：%s → %.0f%%", id, req.Weight), func(x *config.Release) error {
		x.Strategy.Weight = req.Weight
		if x.Status == config.ReleaseRolledBack || x.Status == config.ReleasePaused {
			x.Status = config.ReleaseRunning
		}
		x.StatusReason = ""
		return nil
	})
	if err != nil {
		httpx.Error(w, 400, "%v", err)
		return
	}
	s.event("release_changed", "info", fmt.Sprintf("灰度「%s」比例调整为 %.0f%%", out.Name, req.Weight),
		map[string]any{"release": id, "weight": req.Weight, "version": snap.Version})
	httpx.JSON(w, 200, out)
}

func (s *Server) releaseAction(status, verb, level string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		snap, out, err := s.mutateRelease(id, verb+"："+id, func(x *config.Release) error {
			x.Status = status
			x.StatusReason = ""
			if status == config.ReleaseRolledBack {
				x.Strategy.Weight = 0
			}
			return nil
		})
		if err != nil {
			httpx.Error(w, 400, "%v", err)
			return
		}
		s.event("release_changed", level, verb+"："+out.Name, map[string]any{"release": id, "status": status, "version": snap.Version})
		httpx.JSON(w, 200, out)
	}
}

// poolStat 是观测汇总中单个池的指标。
type poolStat struct {
	Count     int     `json:"count"`
	ErrorRate float64 `json:"error_rate"`
	P99Ms     float64 `json:"p99_ms"`
}

// watchReleases 持续对比灰度池与基线池的指标，越过阈值时自动回滚。
func (s *Server) watchReleases(ctx context.Context) {
	client := &http.Client{Timeout: 3 * time.Second}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, rel := range s.store.Current().Releases {
			ar := rel.AutoRollback
			if rel.Status != config.ReleaseRunning || rel.Strategy.Weight <= 0 || ar == nil || !ar.Enabled {
				continue
			}
			window := ar.WindowS
			if window <= 0 {
				window = 20
			}
			// 只看灰度生效之后的数据
			if since := int(time.Since(rel.UpdatedAt).Seconds()); since < window {
				window = max(since, 3)
			}
			var sum struct {
				Pools map[string]poolStat `json:"pools"`
			}
			resp, err := client.Get(fmt.Sprintf("%s/api/summary?window=%d", s.opts.ObserverURL, window))
			if err != nil {
				continue
			}
			err = json.NewDecoder(resp.Body).Decode(&sum)
			resp.Body.Close()
			if err != nil {
				continue
			}
			if reason := rollbackReason(ar, sum.Pools[rel.CanaryPool], sum.Pools[rel.BaselinePool]); reason != "" {
				s.autoRollback(rel, reason)
			}
		}
	}
}

// rollbackReason 判断是否需要回滚。返回空字符串表示正常。
func rollbackReason(ar *config.AutoRollback, canary, base poolStat) string {
	minSamples := ar.MinSamples
	if minSamples <= 0 {
		minSamples = 50
	}
	if canary.Count < minSamples {
		return ""
	}
	if ar.ErrorRateRatio > 0 {
		minErr := ar.MinErrorRate
		if minErr <= 0 {
			minErr = 0.02
		}
		limit := max(base.ErrorRate*ar.ErrorRateRatio, minErr)
		if canary.ErrorRate > limit {
			return fmt.Sprintf("灰度错误率 %.1f%% 超过阈值 %.1f%%（基线 %.1f%%）", canary.ErrorRate*100, limit*100, base.ErrorRate*100)
		}
	}
	if ar.P99Ratio > 0 && base.P99Ms > 0 && canary.P99Ms > base.P99Ms*ar.P99Ratio && canary.P99Ms-base.P99Ms > 30 {
		return fmt.Sprintf("灰度 P99 %.0fms 超过基线 %.0fms 的 %.1f 倍", canary.P99Ms, base.P99Ms, ar.P99Ratio)
	}
	return ""
}

func (s *Server) autoRollback(rel config.Release, reason string) {
	snap, _, err := s.mutateRelease(rel.ID, "自动回滚灰度："+rel.Name, func(x *config.Release) error {
		x.Status = config.ReleaseRolledBack
		x.StatusReason = reason
		x.Strategy.Weight = 0
		return nil
	})
	if err != nil {
		slog.Error("自动回滚失败", "release", rel.ID, "err", err)
		return
	}
	slog.Warn("灰度已自动回滚", "release", rel.ID, "reason", reason)
	s.event("auto_rollback", "error", fmt.Sprintf("灰度「%s」自动回滚：%s", rel.Name, reason),
		map[string]any{"release": rel.ID, "reason": reason, "version": snap.Version})
}
