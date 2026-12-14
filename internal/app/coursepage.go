package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/course"
	"github.com/nimrc/piano-practice-desktop/internal/score"
)

func statusColor(st course.Status) s.Color {
	switch st {
	case course.Passed:
		return cCorrect
	case course.Practicing:
		return cMissed
	}
	return cTertiary
}

// coursePage is 教程: a book's progress and its pieces; a click opens one
// in 跟弹.
func (a *App) coursePage() {
	showLearned := ui.NewSignal(false)
	type view struct {
		book     course.Book
		entries  []course.Entry
		progress []course.Progress
		current  int
		target   int
		passed   int
		state    course.State
	}
	data := func() view {
		a.Version.Get()
		set := a.Settings.Get()
		b, ok := a.BookOf(a.Book.Get())
		if !ok {
			b = course.Beyer
		}
		v := view{book: b, entries: a.Course(b.ID), state: a.Store.Course(b.ID)}
		for i, e := range v.entries {
			p := course.ProgressOf(i, a.Store.Piece(e.StoreKey()), v.state, set.Pass, e.TargetBpm())
			v.progress = append(v.progress, p)
			if p.Status == course.Passed {
				v.passed++
			}
		}
		v.current = course.Current(v.entries, v.state, func(i int) course.Progress { return v.progress[i] })
		v.target = v.current
		if v.target < 0 {
			v.target = course.Review(v.entries, func(e course.Entry) course.Record { return a.Store.Piece(e.StoreKey()) }, set.Pass)
		}
		return v
	}
	open := func(b string, i int) {
		if a.OpenCourse(b, i) {
			a.Page.Set(PageScore)
		} else {
			a.toast("这首曲子打不开，先练下一首吧。")
		}
	}
	cont := func() {
		v := data()
		if v.target >= 0 {
			open(v.book.ID, v.target)
		}
	}
	ui.Watch(func() Page { return a.Page.Get() }, func(p, _ Page) {
		if p == PageCourse {
			a.Actions = map[string]func(){"start": cont}
			a.OnSpace = cont
		}
	})
	ui.Column().Style(sFill).Children(func() {
		a.header(func() string {
			a.Version.Get()
			b, _ := a.BookOf(a.Book.Get())
			return b.Zh + " · 课程总览"
		}, func(_ func() bool) {
			ui.Spacer()
			ui.DynamicOn(func() int { return a.Version.Get() }, func(int) {
				books := a.Books()
				var names []string
				for _, b := range books {
					names = append(names, b.Zh)
				}
				choice(names, func() int {
					for i, b := range books {
						if b.ID == a.Book.Get() {
							return i
						}
					}
					return 0
				}, func(i int) { a.navigate("course:" + books[i].ID) }).Label("教程")
			})
			ui.Button("已学到…").Tooltip("把学过的曲子一次标成已过关").OnClick(func() { showLearned.Set(true) })
			ui.Button("导入教程…").Tooltip("导入 .zip 教程包（⇧⌘O）").OnClick(a.ImportPack)
			ui.Show(func() bool { _, builtin := course.BookByID(a.Book.Get()); return !builtin }, func() {
				ui.Button("删除教程").Tooltip("删除这本导入的教程（练习记录保留）").OnClick(func() { a.DeletePack(a.Book.Peek()) })
			})
			ui.Box().Style(s.Width(6))
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingX(20), s.PaddingBottom(20), s.Gap(10)).Children(func() {
			ui.DynamicOn(func() int { a.Version.Get(); a.Settings.Get(); a.Book.Get(); return 0 }, func(int) {
				v := data()
				a.courseHero(v.book, v.entries, v.progress, v.current, v.target, v.passed, cont)
				for _, g := range course.Groups(v.entries) {
					if g.Headed() {
						ui.Text(g.Title()).Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(cInk), s.PaddingTop(12), s.PaddingLeft(4))
					}
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFill(s.Fr(1).Min(420))), s.Gap(8)).Children(func() {
						for _, i := range g.Members {
							a.entryCard(v.entries[i], v.progress[i], i == v.current, func() { open(v.book.ID, i) })
						}
					})
				}
			})
		})
	})
	ui.Dialog(showLearned, func(panel ui.Element) {
		v := data()
		panel.Label("已学到哪一首").Style(s.Width(440), s.MaxHeight(620), s.Padding(0))
		ui.Column().Style(s.Padding(18, 20, 8), s.Gap(4)).Children(func() {
			ui.Text("已学到哪一首？").Style(sTitle)
			ui.Text("选中的这一首和它前面的都会标成已过关。").Style(sMuted)
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.PaddingX(12)).Children(func() {
			save := func(i int) {
				st := v.state
				st.LearnedThrough = i
				a.Store.SaveCourse(v.book.ID, st)
				a.Version.Update(func(x int) int { return x + 1 })
				showLearned.Set(false)
			}
			for i, e := range v.entries {
				ui.Row().Style(s.Padding(6, 8), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(cChip))).
					Role(ui.RoleButton).Label(e.Label).OnClick(func() { save(i) }).Children(func() {
					ui.Text(e.Label).Style(sBody, s.Grow(1))
					if i <= v.state.LearnedThrough {
						ui.Text("✓").Style(s.FontWeight(s.Bold), s.TextColor(cCorrect))
					}
				})
			}
		})
		ui.Row().Style(s.Padding(12, 20), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("清除标记").OnClick(func() {
				st := v.state
				st.LearnedThrough = -1
				a.Store.SaveCourse(v.book.ID, st)
				a.Version.Update(func(x int) int { return x + 1 })
				showLearned.Set(false)
			})
			ui.PrimaryButton("完成").OnClick(func() { showLearned.Set(false) })
		})
	})
}

func (a *App) courseHero(b course.Book, entries []course.Entry, progress []course.Progress, current, target, passed int, cont func()) {
	set := a.Settings.Peek()
	stats := a.Store.Stats(time.Now())
	ui.Column().Style(sCard, s.Padding(22), s.Gap(10), s.MarginTop(4)).Children(func() {
		ui.Row().Style(s.Gap(24), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(5), s.MinWidth(0)).Children(func() {
				ui.Text(b.Title).Style(sMuted)
				title := "全部过关"
				if current >= 0 {
					title = "接下来：" + entries[current].Label
				}
				ui.Text(title).Style(s.FontSize(28), s.FontWeight(s.Bold), s.TextColor(cInk))
				if current >= 0 {
					e := entries[current]
					parts := []string{fmt.Sprintf("%s · %s · ♩ = %d", e.Key, e.Time, e.BPM)}
					if e.Focus != "" {
						parts = append(parts, e.Focus)
					}
					ui.Text(strings.Join(parts, " · ")).Style(sBody, s.MaxLines(2))
					if m := progress[current].MissingLine(); m != "" {
						ui.Text(m).Style(sBody, s.FontWeight(s.Medium), s.TextColor(cMissed))
					}
				} else if target >= 0 {
					ui.Text("推荐复习：" + entries[target].Label).Style(sBody)
				}
				ui.Text(fmt.Sprintf("今日 %d 遍 · 约 %d 分钟 · 连续 %d 天 · 累计命中 %d 音", stats.TodayAttempts, stats.TodayMinutes, stats.StreakDays, stats.TotalHits)).Style(sSmall)
			})
			fig := func(v, label string, c s.Color) {
				ui.Column().Style(s.Align(s.Center)).Children(func() {
					ui.Text(v).Style(s.FontSize(36), s.FontWeight(s.Bold), s.TextColor(c))
					ui.Text(label).Style(sSmall)
				})
			}
			fig(fmt.Sprint(passed), "已过关", cInk)
			fig(fmt.Sprint(len(entries)), b.Unit, cSecondary)
			label := "继续练习"
			if current < 0 {
				label = "复习"
			}
			ui.PrimaryButton("").Label(label).Tooltip("空格").Disabled(target < 0).OnClick(cont).Children(func() {
				ui.Icon(playIcon).Style(s.Width(12), s.Height(12))
				ui.Text(label).Style(s.NoWrap(true))
			})
		})
		var ruler ui.Element
		ruler = ui.Box().Label(fmt.Sprintf("全书进度：已过关 %d / %d", passed, len(entries))).Style(s.Width(s.Fill), s.Height(40), s.MarginTop(6)).Draw(func(p *ui.Painter, r ui.Rect) {
			n := float32(max(1, len(progress)))
			pitch := r.W / n
			w := min(6, max(1.5, pitch*0.45))
			for i, pg := range progress {
				h, col := float32(0.28), cTertiary.Alpha(0.6)
				switch pg.Status {
				case course.Passed:
					h, col = 0.62, cCorrect
				case course.Practicing:
					h, col = 0.45, cMissed
				}
				x := r.X + float32(i)*pitch + pitch/2
				p.Line(x, r.Y+r.H, x, r.Y+r.H*(1-h), w, col)
			}
			if current >= 0 {
				x := r.X + float32(current)*pitch + pitch/2
				p.Line(x, r.Y+r.H, x, r.Y+r.H*0.2, max(3, w*1.4), cAccent)
				var caret ui.Path
				caret.MoveTo(x-9, r.Y).LineTo(x+9, r.Y).LineTo(x, r.Y+r.H*0.2).Close()
				p.FillPath(&caret, cAccent)
			}
		})
		_ = ruler
		practicing := 0
		for _, pg := range progress {
			if pg.Status == course.Practicing {
				practicing++
			}
		}
		pass := set.Pass
		crit := "过关标准：按速度模式"
		if pass.RequireBothHands {
			crit += "、双手"
		}
		if pass.Percent == 100 {
			crit += "、原速"
		} else {
			crit += fmt.Sprintf("、%d%% 速度", pass.Percent)
		}
		crit += fmt.Sprintf("、总分 ≥ %d（设置里可改）", pass.Score)
		ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
			ui.Text(fmt.Sprintf("✓ 已过关 %d  ◐ 练习中 %d  ○ 未开始 %d", passed, practicing, len(entries)-passed-practicing)).Style(sSmall, s.Grow(1))
			ui.Text(crit).Style(sSmall)
		})
	})
}

func (a *App) entryCard(e course.Entry, p course.Progress, current bool, onClick func()) {
	sc := statusColor(p.Status)
	ui.Row().Style(sCard, s.Padding(12, 14), s.Gap(12), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(cChip)), s.When(current, s.BorderWidth(2), s.BorderColor(cAccent))).
		Role(ui.RoleButton).Label(e.Label).Tooltip("在跟弹里打开").OnClick(onClick).Children(func() {
		glyph, gc := p.Status.Glyph(), sc
		if current {
			glyph, gc = "▶", cAccent
		}
		ui.Box().Style(s.Width(40), s.Height(40), s.Radius(999), s.Background(cChip), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(glyph).Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(gc))
		})
		ui.Column().Style(s.Grow(1), s.Gap(2), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
				ui.Text(e.Label).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(cInk))
				ui.Text(fmt.Sprintf("%s · %s · ♩ = %d", e.Key, e.Time, e.BPM)).Style(sSmall, s.MaxLines(1))
			})
			var tags []string
			for _, t := range []string{e.Title, e.Focus} {
				if t != "" {
					tags = append(tags, t)
				}
			}
			if e.TeacherPart {
				tags = append(tags, "老师伴奏")
			}
			if h, ok := e.StudentHand(); ok {
				if h == score.Left {
					tags = append(tags, "左手曲")
				} else {
					tags = append(tags, "右手曲")
				}
			}
			if len(tags) > 0 {
				ui.Text(strings.Join(tags, " · ")).Style(s.FontSize(13), s.TextColor(cText), s.MaxLines(1), s.Ellipsis("…"))
			}
		})
		ui.Column().Style(s.Align(s.End), s.Gap(2), s.NoShrink(true)).Children(func() {
			ui.Text(p.Status.Glyph()+" "+p.Status.Zh()).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(sc))
			switch {
			case p.Manual:
				line := "手动标记"
				if r := p.ResultLine(); r != "" {
					line = r + " · " + line
				}
				ui.Text(line).Style(sSmall)
			case p.ResultLine() != "":
				ui.Text(p.ResultLine()).Style(sSmall)
			case p.PracticeLine() != "":
				ui.Text(p.PracticeLine()).Style(sSmall)
			}
			if m := p.MissingLine(); m != "" {
				ui.Text(m).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cMissed))
			}
		})
	})
}
