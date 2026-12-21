package service

import (
	"context"
	"strconv"
	"time"
)

// RunScheduler polls due threads sequentially and never runs more than one
// collection at a time. It returns when ctx is cancelled.
func (s *Service) RunScheduler(ctx context.Context, tick time.Duration) error {
	if tick <= 0 {
		tick = 5 * time.Second
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			threads, err := s.Store.DueThreads(ctx, s.now())
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				s.logf("查询待采集帖子失败：%v", err)
			} else {
				for i, thread := range threads {
					if ctx.Err() != nil {
						return nil
					}
					if i > 0 {
						if err := sleepContext(ctx, time.Second); err != nil {
							return nil
						}
					}
					outcome, err := s.PollThread(ctx, thread.ID)
					if err != nil {
						s.logf("帖子 %d 采集失败：%v", thread.ID, err)
						continue
					}
					s.logf("帖子 %d 采集成功：状态 %s，新增 浏览 %s / 回复 %s / 下载 %s",
						thread.ID, outcome.Thread.Status, fmtDelta(outcome.Increment.ViewsDelta), fmtDelta(outcome.Increment.RepliesDelta), fmtDelta(outcome.Increment.DownloadsDelta))
				}
			}
			timer.Reset(tick)
		}
	}
}

func (s *Service) logf(format string, args ...any) {
	if s.Logger != nil {
		s.Logger.Info(format, args...)
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func fmtDelta(v *int64) string {
	if v == nil {
		return "缺失"
	}
	return strconv.FormatInt(*v, 10)
}
