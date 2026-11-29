package webui

var translations = map[string]map[string]string{
	"en": {
		"app.title":       "Local DNS Manager",
		"nav.records":     "Records",
		"nav.zones":       "Zones",
		"nav.overrides":   "Overrides",
		"nav.settings":    "Settings",
		"record.name":     "Name",
		"record.target":   "Target IP",
		"record.add":      "Add record",
		"status.running":  "DNS server running",
		"status.dns_port": "DNS port",
	},
	"ru": {
		"app.title":       "Менеджер локального DNS",
		"nav.records":     "Записи",
		"nav.zones":       "Зоны",
		"nav.overrides":   "Переопределения",
		"nav.settings":    "Настройки",
		"record.name":     "Имя",
		"record.target":   "Целевой IP",
		"record.add":      "Добавить запись",
		"status.running":  "DNS-сервер запущен",
		"status.dns_port": "Порт DNS",
	},
}

// T returns the localized string, falling back to English, then the key.
func T(locale, key string) string {
	if m, ok := translations[locale]; ok {
		if v, ok := m[key]; ok {
			return v
		}
	}
	if v, ok := translations["en"][key]; ok {
		return v
	}
	return key
}
