package tts

type Voice struct {
	ID       string
	Name     string
	Female   bool
	Language string // BCP 47 primary tag
}

// catalog lists what the product offers. Keep in sync with tools/install_tts.py.
var catalog = []Voice{
	{"ru_RU-irina-medium", "Ирина", true, "ru"},
	{"ru_RU-natasha-medium", "Наташа", true, "ru"},
	{"ru_RU-denis-medium", "Денис", false, "ru"},
	{"ru_RU-dmitri-medium", "Дмитрий", false, "ru"},
	{"ru_RU-ruslan-medium", "Руслан", false, "ru"},
	{"uk_UA-tetiana-high", "Тетяна", true, "uk"},
	{"uk_UA-lada-medium", "Лада", true, "uk"},
	{"uk_UA-mykyta-high", "Микита", false, "uk"},
	{"uk_UA-oleksa-high", "Олекса", false, "uk"},
	{"en_US-kristin-medium", "Kristin", true, "en"},
	{"en_US-john-medium", "John", false, "en"},
}
