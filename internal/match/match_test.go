package match

import "testing"

func TestNormalize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		give string
		want string
	}{
		{"lowercase", "Geladeira", "geladeira"},
		{"accents", "Máquina de Lavar Ação Çã Ü", "maquina de lavar acao ca u"},
		{"hyphen", "Frost-Free", "frost free"},
		{"punctuation and spaces", "  TV, 55\"  OLED!! ", "tv 55 oled"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Normalize(tt.give); got != tt.want {
				t.Errorf("Normalize(%q) = %q, want %q", tt.give, got, tt.want)
			}
		})
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()

	tv := Topic{All: []string{"oled", "c6"}, Any: []string{"55", "65"}, None: []string{"nanocell"}, MaxPrice: 700000}
	tests := []struct {
		name  string
		topic Topic
		title string
		price int64
		want  Verdict
	}{
		{"yes", tv, "Smart TV LG OLED C6 55 polegadas", 650000, Yes},
		{"yes at the ceiling", tv, "TV LG OLED C6 65", 700000, Yes},
		{"above the ceiling", tv, "TV LG OLED C6 65", 700001, No},
		{"none term", tv, "TV LG OLED C6 55 nanocell", 600000, No},
		{"price unknown with max", tv, "TV LG OLED C6 55", 0, Maybe},
		{"price unknown without max", Topic{All: []string{"oled"}}, "TV OLED", 0, Yes},
		{"half of all terms", tv, "TV LG OLED 55", 600000, Maybe},
		{"half of all terms but above the ceiling", tv, "TV LG OLED 55", 700001, No},
		{"half of all terms at the ceiling", tv, "TV LG OLED 55", 700000, Maybe},
		{"half of all terms with unknown price", tv, "TV LG OLED 55", 0, Maybe},
		{"price unknown but any term missing", tv, "TV LG OLED C6", 0, No},
		{"less than half", Topic{All: []string{"a", "b", "c"}}, "a", 1, No},
		{"none term blocks maybe", tv, "TV LG OLED nanocell", 600000, No},
		{"no all term", tv, "TV LG 55", 600000, No},
		{"any missing", tv, "TV LG OLED C6", 600000, No},
		{"multi word and accents", Topic{All: []string{"geladeira frost free"}}, "Geladeira Frost-Free 400L", 1, Yes},
		{"phrase must be contiguous", Topic{All: []string{"frost free"}}, "Frost Total Free", 1, No},
		{"whole words only", Topic{All: []string{"tv"}}, "Ativ Box", 1, No},
		{"accent in term", Topic{All: []string{"máquina"}}, "MAQUINA de lavar", 1, Yes},
		{"empty topic", Topic{}, "anything", 1, No},
		{"any only", Topic{Any: []string{"ps5", "xbox"}}, "Console Xbox Series", 1, Yes},
		{"blank terms ignored", Topic{All: []string{" ", "tv"}}, "TV 4K", 1, Yes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Match(tt.topic, tt.title, tt.price); got != tt.want {
				t.Errorf("Match() = %q, want %q", got, tt.want)
			}
		})
	}
}
