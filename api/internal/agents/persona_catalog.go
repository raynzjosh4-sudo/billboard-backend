package agents

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
)

type PersonaSeedSpec struct {
	SlotOrder       int      `json:"slot_order"`
	Email           string   `json:"email"`
	Username        string   `json:"username"`
	DisplayName     string   `json:"display_name"`
	Bio             string   `json:"bio"`
	CountryCode     string   `json:"country_code"`
	LocationLabel   string   `json:"location_label"`
	AvatarURL       string   `json:"avatar_url"`
	ActivityTier    string   `json:"activity_tier"`
	Topics          []string `json:"topics"`
	TonePrompt      string   `json:"tone_prompt"`
	ActiveStartHour int      `json:"active_start_hour"`
	ActiveEndHour   int      `json:"active_end_hour"`
}

type locationEntry struct {
	Country string
	City    string
}

var (
	firstNames = []string{
		"Amani", "Benson", "Brenda", "Caleb", "Claire", "Daniel", "Diana", "Eddy",
		"Faith", "Felix", "Gloria", "Grace", "Hassan", "Ivan", "Joan", "Joel",
		"Joshua", "Kato", "Kevin", "Lydia", "Maria", "Marvin", "Miriam", "Moses",
		"Nadia", "Namono", "Nathan", "Oliver", "Patience", "Paul", "Phiona", "Rachel",
		"Ronald", "Ruth", "Sam", "Sarah", "Shadia", "Sharon", "Simon", "stella",
		"Tariq", "Timothy", "Titus", "Tracey", "Umar", "Vanessa", "Victor", "Winnie",
		"Zainab", "Zuri",
	}
	lastNames = []string{
		"Kiggundu", "Mukasa", "Namukasa", "Okello", "Ochieng", "Ssemakula", "Byaruhanga",
		"Mugisha", "Nansubuga", "Kasozi", "Wanjiku", "Kamau", "Mutua", "Mwangi",
		"Hassan", "Bakari", "Ndlovu", "Adeyemi", "Mensah", "Diallo", "Boateng",
		"Kato", "Wasswa", "Babirye", "Nakato", "Twinomugisha", "Tumwine", "Nsubuga",
		"Kyazze", "Lule", "Kirabo", "Akech", "Otieno", "Kibet", "Njoroge", "Amina",
	}
	allTopics = []string{"music", "comedy", "sports", "tech", "food", "fashion", "business", "lifestyle"}
	locations = []locationEntry{
		{"UG", "Kampala"}, {"UG", "Wakiso"}, {"UG", "Entebbe"}, {"UG", "Jinja"},
		{"UG", "Mbarara"}, {"UG", "Gulu"}, {"KE", "Nairobi"}, {"KE", "Mombasa"},
		{"TZ", "Dar es Salaam"}, {"RW", "Kigali"}, {"NG", "Lagos"}, {"GH", "Accra"},
		{"GB", "London"}, {"US", "Atlanta"},
	}
	bioTemplates = []string{
		"Sharing daily %s moments from %s.",
		"%s lover · %s vibes ✨",
		"Always up for good %s conversations & chill nights.",
		"Posting %s finds, thoughts & weekend updates.",
		"%s creator based in %s.",
		"Here for laughs, %s & new friends around %s.",
	}
	toneAngles = []string{
		"Warm, upbeat, conversational and relatable. Uses casual East African English naturally.",
		"Witty, punchy one-liners with occasional humor. Keep posts under 160 characters.",
		"Curious and friendly. Often asks a short open question or shares a quick relatable moment.",
		"Laid-back evening commenter who appreciates creative work and local spots.",
		"Energetic supporter who hypes friends, music drops, and match highlights.",
		"Thoughtful creator sharing practical life lessons and hustle reflections.",
	}
)

// BuildDefault1000Personas deterministically generates 1,000 varied personas following
// Billboard's power-law distribution (~7.5% creators, ~24% chatters, ~68.5% quiet).
func BuildDefault1000Personas(avatarBaseURL string) []PersonaSeedSpec {
	rng := rand.New(rand.NewSource(20261230))
	cleanAvatarBase := strings.TrimRight(strings.TrimSpace(avatarBaseURL), "/")
	usedUsernames := make(map[string]struct{}, 1200)
	out := make([]PersonaSeedSpec, 0, 1000)

	for slot := 1; slot <= 1000; slot++ {
		fn := titleWord(firstNames[rng.Intn(len(firstNames))])
		ln := titleWord(lastNames[rng.Intn(len(lastNames))])
		display := fn + " " + ln

		loc := locations[rng.Intn(len(locations))]
		if slot%10 <= 6 {
			// Weight slightly toward Uganda / East Africa core audience.
			loc = locations[rng.Intn(8)]
		}

		t1 := allTopics[rng.Intn(len(allTopics))]
		t2 := allTopics[(rng.Intn(len(allTopics)-1)+1)%len(allTopics)]
		if t2 == t1 {
			t2 = "lifestyle"
		}
		topics := []string{t1, t2}

		baseHandle := strings.ToLower(fmt.Sprintf("%s%s", fn, ln))
		handle := baseHandle
		for suffix := rng.Intn(89) + 10; ; suffix++ {
			if _, exists := usedUsernames[handle]; !exists {
				usedUsernames[handle] = struct{}{}
				break
			}
			handle = fmt.Sprintf("%s%d", baseHandle, suffix)
		}

		tier := TierQuiet
		switch {
		case slot <= 75:
			tier = TierCreator
		case slot <= 315:
			tier = TierChatter
		}

		startHour := 6 + rng.Intn(6) // 06:00..11:00 EAT
		endHour := 18 + rng.Intn(6)  // 18:00..23:00 EAT
		bioTpl := bioTemplates[rng.Intn(len(bioTemplates))]
		bio := fmt.Sprintf(bioTpl, t1, loc.City)
		if strings.Count(bioTpl, "%s") == 1 {
			bio = fmt.Sprintf(bioTpl, t1)
		}

		tone := fmt.Sprintf(
			"You are %s (%s) in %s, %s. %s Interests: %s and %s. Sound like a real person texting on Billboard Status; never mention being an AI or bot unless system policy requires.",
			display, "@"+handle, loc.City, loc.Country,
			toneAngles[rng.Intn(len(toneAngles))], t1, t2,
		)

		avatarURL := ""
		if cleanAvatarBase != "" {
			avatarURL = fmt.Sprintf("%s/slot-%04d.webp", cleanAvatarBase, slot)
		}

		out = append(out, PersonaSeedSpec{
			SlotOrder:       slot,
			Email:           fmt.Sprintf("slot-%04d@agents.internal.alphacloudes.com", slot),
			Username:        handle,
			DisplayName:     display,
			Bio:             bio,
			CountryCode:     loc.Country,
			LocationLabel:   loc.City,
			AvatarURL:       avatarURL,
			ActivityTier:    tier,
			Topics:          topics,
			TonePrompt:      tone,
			ActiveStartHour: startHour,
			ActiveEndHour:   endHour,
		})
	}
	return out
}

func WritePersonasJSON(path string, list []PersonaSeedSpec) error {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func ReadPersonasJSON(path string) ([]PersonaSeedSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list []PersonaSeedSpec
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func titleWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
