package scan

import (
	"strconv"
	"time"
)

func operationLine(entry Entry, status string, links int, elapsed time.Duration, timed, showDepth bool) string {
	label := channelLabel(entry)
	line := "seed-channel: " + label + " status: " + status
	add := func(key, val string) {
		if val == "" {
			return
		}
		line += " | " + key + ": " + val
	}
	if showDepth {
		add("depth", strconv.Itoa(entry.Depth))
	}
	if entry.MessagesRead > 0 {
		add("messages readed", strconv.Itoa(entry.MessagesRead))
	}
	if links > 0 {
		add("links captured", strconv.Itoa(links))
	}
	if entry.Joined {
		add("joined", "yes")
	}
	if entry.Entity != nil && entry.Entity.Type != "" {
		add("type", entry.Entity.Type)
	}
	if entry.From != "" {
		add("from", entry.From)
	}
	if entry.Entity != nil && entry.Entity.ID != 0 {
		add("id", strconv.FormatInt(entry.Entity.ID, 10))
	}
	if timed {
		add("elapsed", formatElapsed(elapsed))
	}
	if (status == "failed" || status == "skipped") && entry.Error != "" {
		add("error", entry.Error)
	}
	return line
}

func channelLabel(entry Entry) string {
	title, user := "", ""
	if entry.Entity != nil {
		title = entry.Entity.Title
		user = entry.Entity.Username
	}
	switch {
	case title != "" && user != "":
		return title + " (@" + user + ")"
	case title != "":
		return title
	case user != "":
		return "(@" + user + ")"
	case entry.Normalized != "":
		return entry.Normalized
	default:
		return entry.Input
	}
}

func formatElapsed(d time.Duration) string {
	if d < time.Second {
		return strconv.FormatInt(d.Milliseconds(), 10) + "ms"
	}
	return strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + "s"
}
