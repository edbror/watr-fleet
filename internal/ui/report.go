package ui

import (
	"fmt"
	"strings"

	"github.com/edbror/watr-fleet/internal/fleet"
	"github.com/edbror/watr-fleet/internal/history"
)

const reportWidth = 60

// RenderReport draws `fleet report`: cost per project and per agent, and
// hours blocked on you vs working, in the dashboard's palette.
func RenderReport(r history.Report, theme string) string {
	applyTheme(themes[themeIndex(theme)])
	var b strings.Builder
	b.WriteString(" " + gradient("⚓ fleet report", colDeep, colViolet) + "  " +
		styleFaint.Render(r.Since.Format("Mon 02 Jan 15:04")+" → "+r.Until.Format("Mon 02 Jan 15:04")) + "\n\n")

	b.WriteString(sectionTitle("COST BY PROJECT", reportWidth) + "\n")
	b.WriteString(reportLines(r.ByProject, func(name string) string { return styleBright.Render(name) }))
	b.WriteString(sectionTitle("COST BY AGENT", reportWidth) + "\n")
	b.WriteString(reportLines(r.ByAgent, func(name string) string { return agentStyle(fleet.Agent(name)).Render(name) }))

	b.WriteString(sectionTitle("HOURS", reportWidth) + "\n")
	for _, st := range []fleet.Status{fleet.StatusWorking, fleet.StatusNeedsYou, fleet.StatusIdle, fleet.StatusError} {
		label := st.String()
		if st == fleet.StatusNeedsYou {
			label = "blocked"
		}
		b.WriteString("   " + statusStyle(st).Render(padRight(label, 24)) +
			styleInk.Render(padLeft(fmt.Sprintf("%.1fh", r.Hours[st.String()]), 10)) + "\n")
	}
	return b.String()
}

func reportLines(lines []history.Line, name func(string) string) string {
	if len(lines) == 0 {
		return "   " + styleFaint.Render("no samples in this window") + "\n\n"
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("   " + name(padRight(valueOrDash(l.Name), 24)) +
			styleAmber.Render(padLeft(costLabel(l.CostUSD), 10)) +
			styleFaint.Render(padLeft(tokensLabel(l.Tokens)+" tok", 14)) + "\n")
	}
	return b.String() + "\n"
}
