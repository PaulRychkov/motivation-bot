package logic

import "strings"

const categoryStudy = "study"

var categoryByPrefix = []struct {
	prefix   string
	category string
}{
	{"com.android.chrome", "browser"},
	{"com.chrome.", "browser"},
	{"org.mozilla.", "browser"},
	{"com.yandex.browser", "browser"},
	{"ru.yandex.searchplugin", "browser"},
	{"com.opera.", "browser"},
	{"com.microsoft.emmx", "browser"},
	{"com.brave.", "browser"},
	{"com.sec.android.app.sbrowser", "browser"},
	{"org.telegram.", "communication"},
	{"org.thunderdog.", "communication"},
	{"com.whatsapp", "communication"},
	{"com.viber.", "communication"},
	{"com.discord", "communication"},
	{"com.microsoft.teams", "communication"},
	{"com.supercell.", "games"},
	{"com.king.", "games"},
	{"com.mojang.", "games"},
	{"com.roblox.", "games"},
	{"com.miHoYo.", "games"},
	{"com.riotgames.", "games"},
	{"com.activision.", "games"},
	{"com.nianticlabs.", "games"},
	{"com.playrix.", "games"},
	{"com.instagram", "social"},
	{"com.zhiliaoapp.musically", "social"},
	{"com.ss.android.ugc", "social"},
	{"com.facebook", "social"},
	{"com.twitter", "social"},
	{"com.snapchat", "social"},
	{"com.reddit", "social"},
	{"com.pinterest", "social"},
	{"com.vkontakte", "social"},
	{"ru.ok.", "social"},
	{"com.google.android.youtube", "video"},
	{"com.netflix", "video"},
	{"tv.twitch", "video"},
	{"com.ivi.", "video"},
	{"ru.kinopoisk", "video"},
	{"ru.rutube", "video"},
	{"dev.rychkov.study", categoryStudy},
}

var gameKeywords = []string{"game", "clash", "royale", "pubg", "minecraft"}

func NormalizeCategory(pkg, phoneCategory string) string {
	p := strings.ToLower(pkg)
	for _, m := range categoryByPrefix {
		if strings.HasPrefix(p, strings.ToLower(m.prefix)) {
			return m.category
		}
	}
	if Distracting(phoneCategory) || phoneCategory == "communication" {
		return phoneCategory
	}
	for _, kw := range gameKeywords {
		if strings.Contains(p, kw) {
			return "games"
		}
	}
	if phoneCategory == "" {
		return "other"
	}
	return phoneCategory
}
