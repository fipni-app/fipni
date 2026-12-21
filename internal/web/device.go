package web

import "strings"

// device names the browser and system from what a browser says it is (its
// User-Agent), for the list of signed-in devices: "Firefox" and "Linux", say.
// A browser can say anything, so this only helps the person tell their
// devices apart; it proves nothing. Only names from these lists are kept,
// never the text itself; "" means not known.
func device(userAgent string) (browser, system string) {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(userAgent, w) {
				return true
			}
		}
		return false
	}
	// The order matters: most browsers also name the ones they grew from.
	switch {
	case has("Edg/", "EdgA/", "EdgiOS/"):
		browser = "Edge"
	case has("OPR/", "Opera"):
		browser = "Opera"
	case has("Firefox/", "FxiOS/"):
		browser = "Firefox"
	case has("Chrome/", "CriOS/", "Chromium/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	switch {
	case has("Windows"):
		system = "Windows"
	case has("iPhone", "iPad", "iPod"):
		system = "iOS"
	case has("Android"):
		system = "Android"
	case has("CrOS"):
		system = "ChromeOS"
	case has("Macintosh", "Mac OS X"):
		system = "macOS"
	case has("Linux", "X11"):
		system = "Linux"
	}
	return browser, system
}
