package app

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/nimrc/piano-practice-desktop/internal/music"
	"github.com/nimrc/piano-practice-desktop/internal/practice"
	"github.com/nimrc/piano-practice-desktop/internal/store"
)

// Version is the app's version: mygo.json's, linked into the build.
func Version() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return "dev"
}

// handsCredit names where the robot hands come from.
const handsCredit = "机器手的代码和模型来自 github.com/csimpkins22/mechanical-pianist（该仓库没有许可证）。"

// ShowAbout is 关于钢琴练习: the version and the credits.
func ShowAbout() {
	credits := "乐谱字体 Bravura（SIL OFL）。钢琴采样 FreePats Upright Piano KW。图标 Lucide（ISC）。"
	if handsBuilt {
		credits = handsCredit + "\n" + credits
	}
	mygo.App.ShowAboutPanel(mygo.AboutPanelOptions{ApplicationName: "钢琴练习", ApplicationVersion: Version(), Credits: credits})
}

// OpenSettings shows the Settings window (⌘,), one at a time.
func (a *App) OpenSettings() {
	if a.settingsWin != nil && !a.settingsWin.IsDestroyed() {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		return
	}
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           "设置",
		Width:           560,
		Height:          520,
		MinWidth:        480,
		MinHeight:       400,
		DisableMaximize: true,
		StateKey:        "settings",
		Content:         ui.View(a.settingsView),
	})
}

func (a *App) settingsView() {
	c := ui.Current()
	a.applyTheme(c)
	tab := ui.NewSignal(0)
	set := func() store.Settings { return a.Settings.Get() }
	ui.Column().Style(sFill, s.Background(cCanvas)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.PaddingY(12)).Children(func() {
			ui.Segmented(tab, "通用", "跟弹与判定", "过关标准", "统计").Label("设置分类")
		})
		ui.Divider()
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 28), s.Gap(4)).Children(func() {
			ui.TabPanels(tab, func() {
				settingRow("外观", "", func() {
					choice([]string{"跟随系统", "浅色", "深色"}, func() int {
						return map[store.Appearance]int{store.System: 0, store.Light: 1, store.Dark: 2}[set().Appearance]
					}, func(i int) {
						a.UpdateSettings(func(x *store.Settings) { x.Appearance = []store.Appearance{store.System, store.Light, store.Dark}[i] })
					}).Label("外观")
				})
				settingRow("音名", "", func() {
					choice([]string{"C D E", "do re mi"}, func() int { return int(set().Naming) }, func(i int) {
						a.UpdateSettings(func(x *store.Settings) { x.Naming = music.Naming(i) })
					}).Label("音名")
				})
				settingRow("谱面大小", "也可用 ⌘+ / ⌘− 调整", func() {
					stepper(func() int { return set().ScoreZoom }, func(v int) { a.UpdateSettings(func(x *store.Settings) { x.ScoreZoom = v }) }, 80, 140, 10, "%d%%")
				})
				settingRow("黑键用降号拼写", "D♭ 而不是 C♯", func() {
					toggle("黑键用降号拼写", func() bool { return set().PreferFlat }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.PreferFlat = v }) })
				})
				settingRow("锚点辅助线", "C3 · F3 · C4 · G4 · C5", func() {
					toggle("锚点辅助线", func() bool { return set().ShowLandmarks }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.ShowLandmarks = v }) })
				})
				settingRow("App 跟随 MIDI 输入发声", "MIDI 键盘没有喇叭时打开", func() {
					toggle("App 跟随 MIDI 输入发声", func() bool { return set().MonitorInput }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.MonitorInput = v }) })
				})
				if handsBuilt {
					settingRow("机器手", "示范和等待模式下显示机器手", func() {
						toggle("机器手", func() bool { return set().ShowHands }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.ShowHands = v }) })
					})
				}
			}, func() {
				settingRow("起始速度", fmt.Sprintf("慢速，默认 ♩ = %d；原速是每首曲子自己的速度", practice.SlowQuarterBpm), func() {
					stepper(func() int { return set().StartBpm }, func(v int) { a.UpdateSettings(func(x *store.Settings) { x.StartBpm = v }) }, 30, 200, 5, "♩ = %d")
				})
				settingRow("渐进提速", "按速度模式下过关后升一档，到原速为止", func() {
					toggle("渐进提速", func() bool { return set().AutoSpeedUp }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.AutoSpeedUp = v }) })
				})
				settingRow("提速需要的分数", "", func() {
					stepper(func() int { return set().LadderScore }, func(v int) { a.UpdateSettings(func(x *store.Settings) { x.LadderScore = v }) }, 50, 100, 5, "%d")
				})
				ui.Dynamic(func() {
					t := set().Tolerance
					settingRow("判定松紧度", fmt.Sprintf("误差容限 ±%d ms · 满分 ±%d ms", int(t.Ms()), int(t.FullCreditMs())), func() {
						choice([]string{"宽松", "标准", "严格"}, func() int {
							for i, x := range practice.Tolerances {
								if x == set().Tolerance {
									return i
								}
							}
							return 1
						}, func(i int) { a.UpdateSettings(func(x *store.Settings) { x.Tolerance = practice.Tolerances[i] }) }).Label("判定松紧度")
					})
				})
				settingRow("长音时值检测", "按速度模式下检测长音是否按够拍数", func() {
					toggle("长音时值检测", func() bool { return set().CheckDuration }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.CheckDuration = v }) })
				})
			}, func() {
				ui.Text("一首曲子按速度模式完整弹一遍，达到下面的标准就算过关。").Style(sMuted, s.PaddingBottom(6))
				settingRow("必须双手", "", func() {
					toggle("必须双手", func() bool { return set().Pass.RequireBothHands }, func(v bool) { a.UpdateSettings(func(x *store.Settings) { x.Pass.RequireBothHands = v }) })
				})
				settingRow("速度至少", "原速的百分比", func() {
					stepper(func() int { return set().Pass.Percent }, func(v int) { a.UpdateSettings(func(x *store.Settings) { x.Pass.Percent = v }) }, 50, 120, 5, "%d%%")
				})
				settingRow("总分至少", "", func() {
					stepper(func() int { return set().Pass.Score }, func(v int) { a.UpdateSettings(func(x *store.Settings) { x.Pass.Score = v }) }, 50, 100, 5, "%d")
				})
			}, func() {
				ui.Dynamic(func() {
					a.Version.Get()
					st := a.Store.Stats(time.Now())
					settingRow("今日练习", "", func() { ui.Text(fmt.Sprintf("%d 遍 · %d 分钟", st.TodayAttempts, st.TodayMinutes)).Style(sBody) })
					settingRow("连续打卡", "累计练习 "+strconv.Itoa(st.TotalDays)+" 天", func() {
						ui.Text(fmt.Sprintf("%d 天", st.StreakDays)).Style(sBody, s.TextColor(cAccent))
					})
					settingRow("累计命中音符", "", func() { ui.Text(fmt.Sprintf("%d 个", st.TotalHits)).Style(sBody) })
					settingRow("版本", "", func() { ui.Text(Version()).Style(sMuted) })
				})
			})
		})
	})
}
