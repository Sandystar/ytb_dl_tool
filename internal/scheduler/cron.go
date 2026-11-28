package scheduler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"ytb-dl-tool/internal/config"
)

// CronSchedule represents a parsed 5-field standard cron expression (minute hour dom month dow).
type CronSchedule struct {
	minutes map[int]bool
	hours   map[int]bool
	dom     map[int]bool
	months  map[int]bool
	dow     map[int]bool
	domWild bool
	dowWild bool
}

func BuildEffectiveCron(cfg config.ScheduleConfig) (string, error) {
	switch cfg.Mode {
	case "daily":
		h, m, err := parseHHMM(cfg.DailyTime)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d %d * * *", m, h), nil
	case "weekly":
		h, m, err := parseHHMM(cfg.DailyTime)
		if err != nil {
			return "", err
		}
		days := cfg.WeekDays
		if len(days) == 0 {
			days = []int{0}
		}
		valid := make([]string, 0, len(days))
		seen := map[int]bool{}
		ints := make([]int, 0, len(days))
		for _, d := range days {
			dNorm := d % 7
			if dNorm < 0 {
				dNorm += 7
			}
			if !seen[dNorm] {
				seen[dNorm] = true
				ints = append(ints, dNorm)
			}
		}
		sort.Ints(ints)
		for _, d := range ints {
			valid = append(valid, strconv.Itoa(d))
		}
		return fmt.Sprintf("%d %d * * %s", m, h, strings.Join(valid, ",")), nil
	default:
		expr := strings.TrimSpace(cfg.CronExpr)
		if _, err := ParseCron(expr); err != nil {
			return expr, err
		}
		return expr, nil
	}
}

func ParseCron(expr string) (*CronSchedule, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("Cron 表达式必须包含 5 个字段 (分 时 日 月 周)：%q", expr)
	}
	mins, err := parseCronField(fields[0], 0, 59, false)
	if err != nil {
		return nil, fmt.Errorf("分钟字段无效：%w", err)
	}
	hrs, err := parseCronField(fields[1], 0, 23, false)
	if err != nil {
		return nil, fmt.Errorf("小时字段无效：%w", err)
	}
	dom, err := parseCronField(fields[2], 1, 31, false)
	if err != nil {
		return nil, fmt.Errorf("日期字段无效：%w", err)
	}
	mon, err := parseCronField(fields[3], 1, 12, false)
	if err != nil {
		return nil, fmt.Errorf("月份字段无效：%w", err)
	}
	dow, err := parseCronField(fields[4], 0, 7, true)
	if err != nil {
		return nil, fmt.Errorf("星期字段无效：%w", err)
	}
	return &CronSchedule{
		minutes: mins,
		hours:   hrs,
		dom:     dom,
		months:  mon,
		dow:     dow,
		domWild: fields[2] == "*",
		dowWild: fields[4] == "*",
	}, nil
}

func (cs *CronSchedule) Matches(t time.Time) bool {
	if !cs.months[int(t.Month())] || !cs.hours[t.Hour()] || !cs.minutes[t.Minute()] {
		return false
	}
	domMatch := cs.dom[t.Day()]
	dowMatch := cs.dow[int(t.Weekday())]

	if cs.domWild && cs.dowWild {
		return true
	}
	if cs.domWild {
		return dowMatch
	}
	if cs.dowWild {
		return domMatch
	}
	// Standard Vixie cron semantics: when both DOM and DOW are restricted, either matching triggers
	return domMatch || dowMatch
}

func (cs *CronSchedule) NextRuns(from time.Time, count int) []time.Time {
	if count <= 0 {
		return nil
	}
	cur := from.Truncate(time.Minute).Add(time.Minute)
	limit := cur.AddDate(2, 0, 0)
	var out []time.Time
	for cur.Before(limit) && len(out) < count {
		if !cs.months[int(cur.Month())] {
			cur = time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, cur.Location())
			continue
		}
		domMatch := cs.dom[cur.Day()]
		dowMatch := cs.dow[int(cur.Weekday())]
		dayOK := (cs.domWild && cs.dowWild) || (cs.domWild && dowMatch) || (cs.dowWild && domMatch) || (!cs.domWild && !cs.dowWild && (domMatch || dowMatch))
		if !dayOK {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, cur.Location())
			continue
		}
		if !cs.hours[cur.Hour()] {
			cur = time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour()+1, 0, 0, 0, cur.Location())
			continue
		}
		if cs.minutes[cur.Minute()] {
			out = append(out, cur)
		}
		cur = cur.Add(time.Minute)
	}
	return out
}

func parseCronField(field string, minVal, maxVal int, mapSevenToZero bool) (map[int]bool, error) {
	out := make(map[int]bool)
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("空字段片段")
		}
		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			sp := strings.SplitN(part, "/", 2)
			rangePart = sp[0]
			s, err := strconv.Atoi(sp[1])
			if err != nil || s <= 0 {
				return nil, fmt.Errorf("无效步长 %q", part)
			}
			step = s
		}

		var start, end int
		if rangePart == "*" {
			start, end = minVal, maxVal
		} else if strings.Contains(rangePart, "-") {
			rp := strings.SplitN(rangePart, "-", 2)
			s, e1 := strconv.Atoi(rp[0])
			e, e2 := strconv.Atoi(rp[1])
			if e1 != nil || e2 != nil || s < minVal || e > maxVal || s > e {
				return nil, fmt.Errorf("无效范围 %q", part)
			}
			start, end = s, e
		} else {
			v, err := strconv.Atoi(rangePart)
			if err != nil || v < minVal || v > maxVal {
				return nil, fmt.Errorf("数值超出范围 [%d-%d]：%q", minVal, maxVal, part)
			}
			if strings.Contains(part, "/") {
				start, end = v, maxVal
			} else {
				start, end = v, v
			}
		}

		for v := start; v <= end; v += step {
			actual := v
			if mapSevenToZero && actual == 7 {
				actual = 0
			}
			out[actual] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未匹配任何时间点")
	}
	return out, nil
}

func parseHHMM(s string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("时间格式应为 HH:MM：%q", s)
	}
	h, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("无效时间：%q", s)
	}
	return h, m, nil
}
