package workspace

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

type KeywordGroup struct {
	ID            string
	Terms         []string
	CaseSensitive bool
	File          string
}

type FilterProfile struct {
	ID                 string
	Extends            []string
	DownloadConditions string
	IncludeGroups      []string
	ExcludeGroups      []string
	File               string
}

type ResolvedPolicy struct {
	DownloadConditions string
	IncludedGroups     []KeywordGroup
	ExcludedGroups     []KeywordGroup
}

func ValidateIdentifier(id string, label string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%s ID 必须匹配 ^[a-z][a-z0-9_-]*$：%s", label, id)
	}
	return nil
}

func DeduplicateTerms(terms []string, caseSensitive bool) ([]string, error) {
	seen := make(map[string]struct{}, len(terms))
	out := make([]string, 0, len(terms))
	for _, raw := range terms {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		for _, r := range t {
			if !unicode.IsPrint(r) {
				return nil, fmt.Errorf("关键词包含不可打印字符：%q", t)
			}
		}
		key := t
		if !caseSensitive {
			key = strings.ToLower(t)
		}
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("关键词组至少需要一个非空词条")
	}
	return out, nil
}

func ResolveAllProfiles(groups []KeywordGroup, profiles []FilterProfile) (map[string]ResolvedPolicy, error) {
	groupMap := make(map[string]KeywordGroup, len(groups))
	for _, g := range groups {
		if err := ValidateIdentifier(g.ID, "关键词组"); err != nil {
			return nil, err
		}
		if _, dup := groupMap[g.ID]; dup {
			return nil, fmt.Errorf("关键词组 ID 重复：%s", g.ID)
		}
		deduped, err := DeduplicateTerms(g.Terms, g.CaseSensitive)
		if err != nil {
			return nil, fmt.Errorf("关键词组 %s：%w", g.ID, err)
		}
		g.Terms = deduped
		groupMap[g.ID] = g
	}

	profileMap := make(map[string]FilterProfile, len(profiles))
	for _, p := range profiles {
		if err := ValidateIdentifier(p.ID, "过滤方案"); err != nil {
			return nil, err
		}
		if _, dup := profileMap[p.ID]; dup {
			return nil, fmt.Errorf("过滤方案 ID 重复：%s", p.ID)
		}
		p.DownloadConditions = strings.TrimSpace(p.DownloadConditions)
		profileMap[p.ID] = p
	}

	memo := make(map[string]ResolvedPolicy, len(profiles))

	var resolve func(id string, stack []string) (ResolvedPolicy, error)
	resolve = func(id string, stack []string) (ResolvedPolicy, error) {
		if cached, ok := memo[id]; ok {
			return cached, nil
		}
		prof, ok := profileMap[id]
		if !ok {
			return ResolvedPolicy{}, fmt.Errorf("过滤方案不存在：%s", id)
		}
		for _, prev := range stack {
			if prev == id {
				return ResolvedPolicy{}, fmt.Errorf("检测到过滤方案循环继承：%s -> %s", strings.Join(stack, " -> "), id)
			}
		}

		inheritedConds := make(map[string]struct{})
		var inc []KeywordGroup
		var exc []KeywordGroup

		nextStack := append(append([]string(nil), stack...), id)
		for _, parentID := range prof.Extends {
			parentPolicy, err := resolve(parentID, nextStack)
			if err != nil {
				return ResolvedPolicy{}, err
			}
			if parentPolicy.DownloadConditions != "" {
				inheritedConds[parentPolicy.DownloadConditions] = struct{}{}
			}
			inc = append(inc, parentPolicy.IncludedGroups...)
			exc = append(exc, parentPolicy.ExcludedGroups...)
		}

		var finalCond string
		if prof.DownloadConditions != "" {
			finalCond = prof.DownloadConditions
		} else if len(inheritedConds) == 1 {
			for k := range inheritedConds {
				finalCond = k
			}
		} else if len(inheritedConds) > 1 {
			return ResolvedPolicy{}, fmt.Errorf("过滤方案 %s 继承了多个不同的 download_conditions，请显式指定最终表达式", id)
		}

		for _, gid := range prof.IncludeGroups {
			g, exists := groupMap[gid]
			if !exists {
				return ResolvedPolicy{}, fmt.Errorf("过滤方案 %s 引用了不存在的关键词组：%s", id, gid)
			}
			inc = append(inc, g)
		}
		for _, gid := range prof.ExcludeGroups {
			g, exists := groupMap[gid]
			if !exists {
				return ResolvedPolicy{}, fmt.Errorf("过滤方案 %s 引用了不存在的关键词组：%s", id, gid)
			}
			exc = append(exc, g)
		}

		dedupInc := deduplicateGroups(inc)
		dedupExc := deduplicateGroups(exc)

		incSet := make(map[string]struct{}, len(dedupInc))
		for _, g := range dedupInc {
			incSet[g.ID] = struct{}{}
		}
		var conflicts []string
		for _, g := range dedupExc {
			if _, clash := incSet[g.ID]; clash {
				conflicts = append(conflicts, g.ID)
			}
		}
		if len(conflicts) > 0 {
			sort.Strings(conflicts)
			return ResolvedPolicy{}, fmt.Errorf("过滤方案 %s 中关键词组不能同时包含与排除：%s", id, strings.Join(conflicts, ", "))
		}

		res := ResolvedPolicy{
			DownloadConditions: finalCond,
			IncludedGroups:     dedupInc,
			ExcludedGroups:     dedupExc,
		}
		memo[id] = res
		return res, nil
	}

	for _, p := range profiles {
		if _, err := resolve(p.ID, nil); err != nil {
			return nil, err
		}
	}
	return memo, nil
}

func CompileMatchFilter(policy ResolvedPolicy) string {
	var parts []string
	if policy.DownloadConditions != "" {
		parts = append(parts, policy.DownloadConditions)
	}
	for _, g := range policy.IncludedGroups {
		parts = append(parts, "title~="+compileGroupPattern(g))
	}
	for _, g := range policy.ExcludedGroups {
		parts = append(parts, "title!~="+compileGroupPattern(g))
	}
	return strings.Join(parts, "&")
}

func compileGroupPattern(g KeywordGroup) string {
	escaped := make([]string, 0, len(g.Terms))
	for _, term := range g.Terms {
		escaped = append(escaped, escapeLiteralTerm(term))
	}
	pattern := "(?:" + strings.Join(escaped, "|") + ")"
	if g.CaseSensitive {
		return pattern
	}
	return "(?i:" + pattern + ")"
}

func escapeLiteralTerm(term string) string {
	var b strings.Builder
	for _, ch := range term {
		if ch == '&' {
			b.WriteString(`\x26`)
		} else {
			b.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	return b.String()
}

func deduplicateGroups(groups []KeywordGroup) []KeywordGroup {
	seen := make(map[string]int, len(groups))
	out := make([]KeywordGroup, 0, len(groups))
	for _, g := range groups {
		if idx, exists := seen[g.ID]; exists {
			out[idx] = g
		} else {
			seen[g.ID] = len(out)
			out = append(out, g)
		}
	}
	return out
}
