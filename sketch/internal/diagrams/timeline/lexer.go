package timeline

import (
	"tuios.dev/sketch/internal/diagrams/common"
	"tuios.dev/sketch/internal/util"
)

// Token types.
const (
	T_END = iota
	T_EOF
	T_INVALID
	T_NEWLINE
	T_timeline
	T_timeline_lr
	T_timeline_td
	T_title
	T_acc_title
	T_acc_title_value
	T_acc_descr
	T_acc_descr_value
	T_acc_descr_multiline_value
	T_section
	T_period
	T_event
)

var TOKEN_NAMES = [...]string{
	"$end",
	"EOF",
	"INVALID",
	"NEWLINE",
	"timeline",
	"timeline_lr",
	"timeline_td",
	"title",
	"acc_title",
	"acc_title_value",
	"acc_descr",
	"acc_descr_value",
	"acc_descr_multiline_value",
	"section",
	"period",
	"event",
}

func tokenize(src string) common.ScanTokens {
	n := len(src)
	out := common.ScanTokens{}
	p := 0

	emit := func(typ, e int) {
		out.Types = append(out.Types, typ)
		out.Texts = append(out.Texts, src[p:e])
		out.Starts = append(out.Starts, p)
		p = e
	}

	for {
		p = common.SkipTrivia(src, p)
		if p >= n {
			break
		}
		c := common.RuneAt(src, p)
		e := p + 1
		if c == 10 {
			for common.RuneAt(src, e) == 10 {
				e++
			}
			emit(T_NEWLINE, e)
			continue
		}
		if common.KeywordAt(src, p, "timeline") {
			e = p + 8
			for common.RuneAt(src, e) == 32 || common.RuneAt(src, e) == 9 {
				e++
			}
			lr := common.KeywordAt(src, e, "lr")
			if e > p+8 && (lr || common.KeywordAt(src, e, "td")) && !util.IsWord(common.RuneAt(src, e+2)) {
				if lr {
					emit(T_timeline_lr, e+2)
				} else {
					emit(T_timeline_td, e+2)
				}
				continue
			}
			if !util.IsWord(common.RuneAt(src, p+8)) {
				emit(T_timeline, p+8)
				continue
			}
		}
		if common.KeywordAt(src, p, "title") {
			e = p + 5
			for common.RuneAt(src, e) != 10 && util.IsSpace(common.RuneAt(src, e)) {
				e += common.SizeAt(src, e)
			}
			if e >= n || common.RuneAt(src, e) == 10 {
				p = e
				continue
			}
			if s := common.SpaceAt(src, p+5); s > 0 && common.RuneAt(src, p+5) != 13 {
				emit(T_title, common.LineEnd(src, p+5+s))
				continue
			}
		}
		e = common.Accessibility(src, p, &out, T_acc_title)
		if e != p {
			p = e
			continue
		}
		if s := common.SpaceAt(src, p+7); common.KeywordAt(src, p, "section") && s > 0 {
			from := p + 7 + s
			e = from
			for e < n && src[e] != ':' && src[e] != '\n' {
				e++
			}
			if e > from {
				emit(T_section, e)
				continue
			}
		}
		if c != 58 {
			e = p + common.SizeAt(src, p)
			for e < n && src[e] != '#' && src[e] != ':' && src[e] != '\n' {
				e++
			}
			emit(T_period, e)
			continue
		}
		if s := common.SpaceAt(src, p+1); s > 0 {
			from := p + 1 + s
			for e = from; e < n; e++ {
				k := src[e]
				if k == '\n' || (k == ':' && common.SpaceAt(src, e+1) > 0) {
					break
				}
			}
			if e > from {
				emit(T_event, e)
				continue
			}
		}
		emit(T_INVALID, p+1)
	}

	if len(out.Starts) == 0 || out.Starts[len(out.Starts)-1] < n {
		emit(T_EOF, n)
	}
	emit(T_END, n)
	return out
}
