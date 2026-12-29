package help

type HelpStep struct {
	Title  string
	Detail string
}

type HelpTopic struct {
	Slug       string
	Category   string
	InApp      string
	Title      string
	Summary    string
	Steps      []HelpStep
	Bullets    []string
	Privacy    string
	ReadTime   string
}

var topics = []HelpTopic{
	{
		Slug:     "bells",
		Category: "Core",
		InApp:    "Status Bell Icon · Profile Bell · Bells Screen",
		ReadTime: "3 min read",
		Title:    "How Bells Work",
		Summary:  "Bells let you exchange WhatsApp numbers, phone numbers, emails, social links, or Voice Pings privately without exposing your personal contact info publicly.",
		Steps: []HelpStep{
			{Title: "Tap a creator's Bell icon", Detail: "Open any active status or creator profile and tap the Bell button to pick a contact channel."},
			{Title: "Private until mutual approval", Detail: "Nothing is shared until the recipient taps Agree & Save or Send mine back."},
			{Title: "Automatic 24-hour cleanup", Detail: "Standard Bells disappear after 24 hours; status replies expire automatically with their status."},
		},
		Bullets: []string{
			"17 supported Bell channels across Phone, Email, Social links, Voice Ping, and Location pins.",
			"Accept, Copy, or Reply directly from Android Conversations notifications.",
			"Your personal phone number and email never appear publicly on your profile.",
		},
		Privacy: "Your phone number and email are never shown publicly on Billboard. Only you choose who receives them.",
	},
	{
		Slug:     "statuses",
		Category: "Core",
		InApp:    "Add Status (+) · Updates · Profile Book Deck",
		ReadTime: "3 min read",
		Title:    "24-Hour Statuses & Formats",
		Summary:  "Share Photo, compressed adaptive Video, Styled Text, Voice clips, Collages, and Polls with segmented Billboard Blue rings.",
		Steps: []HelpStep{
			{Title: "Open Add Status", Detail: "Tap + Post on Profile or My status on Updates to open Camera, Gallery, Text, Voice, or Collage."},
			{Title: "Choose your audience", Detail: "Pick Public, Followers only, or Close friends before pressing Share."},
		},
		Bullets: []string{
			"Photos export as sharp WebP tiers and videos compress before adaptive playback.",
			"Your own statuses appear neatly in Profile and Updates without cluttering other people's feeds.",
			"Segmented rings update automatically as active statuses are posted or viewed.",
		},
		Privacy: "Every status expires cleanly after 24 hours and disappears immediately if deleted.",
	},
	{
		Slug:     "status-privacy",
		Category: "Privacy & Safety",
		InApp:    "Settings → Status privacy · Choose Audience Sheet",
		ReadTime: "3 min read",
		Title:    "Status Privacy",
		Summary:  "Choose who can view each status you share before posting. Your default audience applies automatically to new updates.",
		Steps: []HelpStep{
			{Title: "Set a default audience", Detail: "Go to Settings → Status privacy to pick Public, Followers, or Close friends."},
			{Title: "Override per post", Detail: "Tap the audience pill inside any status editor right before sharing."},
		},
		Bullets: []string{
			"Public: Anyone on Billboard can discover your status in Updates and on your profile.",
			"Followers: Only accounts following you can view.",
			"Close friends: Share privately with your selected inner circle.",
		},
		Privacy: "You can override your default audience or pause comments, reactions, and location labels at any time.",
	},
	{
		Slug:     "linked-accounts",
		Category: "Account & Settings",
		InApp:    "Settings → Account & security → Sign-in methods",
		ReadTime: "3 min read",
		Title:    "Linked Sign-In Methods",
		Summary:  "Linking more than one sign-in method keeps your account recoverable even if you switch phones or lose your SIM card.",
		Steps: []HelpStep{
			{Title: "Open Sign-in methods", Detail: "Check Google, Email, and Phone connection status in Settings."},
			{Title: "Add a backup login", Detail: "Verify an Email OTP or Phone SMS OTP alongside Google Sign-In."},
		},
		Bullets: []string{
			"Link Google for fast one-tap sign-in across Android devices.",
			"Link your Email address to receive 6-digit login and recovery codes.",
			"Link your Phone number so friends can discover you via contact sync.",
		},
		Privacy: "Your linked email address and phone number are encrypted and never displayed to other users.",
	},
	{
		Slug:     "contact-sync",
		Category: "Privacy & Safety",
		InApp:    "Status Feed Sync Card · Settings",
		ReadTime: "3 min read",
		Title:    "Contact Sync & Privacy",
		Summary:  "Find friends who already use Billboard while keeping your address book private with on-device SHA-256 hashing.",
		Steps: []HelpStep{
			{Title: "Opt in from the Sync Contacts card", Detail: "Tap Sync contacts inside Updates or your Status feed whenever you choose."},
			{Title: "On-device SHA-256 hashing", Detail: "Phone numbers and emails are hashed locally before any match check runs."},
		},
		Bullets: []string{
			"Phone numbers and emails are converted to irreversible SHA-256 hashes right on your phone.",
			"Billboard never uploads contact names or raw phone numbers to our servers.",
			"Matches appear inside your discovery feed so you can follow people you already know.",
		},
		Privacy: "You remain in full control and can skip contact sync or clear synced hashes anytime.",
	},
	{
		Slug:     "mentions",
		Category: "Core",
		InApp:    "Editor @ Button · Notifications",
		ReadTime: "2 min read",
		Title:    "Private Status Mentions",
		Summary:  "Tag up to 5 real Billboard accounts privately on a status without cluttering your post.",
		Steps: []HelpStep{
			{Title: "Tap @ in any editor", Detail: "Search creators and pick up to 5 people to mention."},
		},
		Bullets: []string{
			"Mentioned people receive a private notification when your status goes live.",
			"Your selected audience privacy setting continues to apply.",
			"Phone numbers and email addresses stay hidden.",
		},
		Privacy: "Private mentions do not expose your contact details or change your audience setting.",
	},
	{
		Slug:     "status-insights",
		Category: "Core",
		InApp:    "Profile Deck Counter Pill · Updates → My status",
		ReadTime: "3 min read",
		Title:    "Status Views & Insights",
		Summary:  "Track genuine engagement across your active 24-hour statuses in real time inside the split-view Status Activity sheet.",
		Steps: []HelpStep{
			{Title: "Tap your status stats pill", Detail: "Inspect Views (eye icon), Emoji Reactions, Comments, Replies, and Shares."},
		},
		Bullets: []string{
			"Your own views, reactions, and profile visits are never counted in your stats.",
			"Tap Reply directly on viewer comments inside the Status Activity sheet.",
			"Counts batch reliably so popular statuses stay fast.",
		},
		Privacy: "Only the owner of a status can see the list of people who viewed or interacted with it.",
	},
	{
		Slug:     "comments",
		Category: "Core",
		InApp:    "Status Bottom Bar → Comments",
		ReadTime: "3 min read",
		Title:    "Comments & Replies",
		Summary:  "Join public conversations under active 24-hour statuses with threaded replies, quick emojis, edits, pins, and moderation.",
		Steps: []HelpStep{
			{Title: "Swipe right to quote-reply", Detail: "Swipe right or tap Reply on any comment to keep conversations threaded cleanly."},
		},
		Bullets: []string{
			"Swipe right on any comment (or tap Reply) to quote and reply directly inside its thread.",
			"Double-tap to like, or long-press for Copy, Edit (within 15 minutes), Pin, Delete, or Report.",
			"Use public comments for open discussion and ring a Bell when you want to exchange contact details privately.",
		},
		Privacy: "Comments follow the audience of the status they belong to. Blocked users and reported comments stay hidden.",
	},
	{
		Slug:     "editor-tools",
		Category: "Creation",
		InApp:    "Media Editor · Text · Voice Composer",
		ReadTime: "4 min read",
		Title:    "Editor, Filters, Mosaic & Stickers",
		Summary:  "Capture full-bleed photos and videos, swipe up for GPU filters, blur sensitive areas with Mosaic, and layer interactive stickers.",
		Bullets: []string{
			"Precision Crop and 90° Rotate without shrinking frame edges.",
			"Draw, Marker, and Mosaic blur before export.",
			"Interactive Location, Time, Photo, Video PiP, Music, Question, and Add yours stickers.",
		},
		Privacy: "Mosaic blurring and crops are baked directly into the exported file on your device.",
	},
	{
		Slug:     "notifications",
		Category: "Account & Settings",
		InApp:    "Settings → Notifications · Inbox Sheet",
		ReadTime: "3 min read",
		Title:    "Notifications, Sounds & Actions",
		Summary:  "Deliver Android Conversations alerts with sender avatars, custom Bell chimes, and inline shade actions.",
		Bullets: []string{
			"Quick shade actions: REPLY, ACCEPT, COPY, MARK AS READ, and MUTE.",
			"Separate channels for Bells, Replies, Reactions, Followers, and Reminders.",
		},
		Privacy: "Customize every alert category independently from Settings → Notifications.",
	},
	{
		Slug:     "offline-mode",
		Category: "Privacy & Safety",
		InApp:    "Status Viewer · Updates · Profile · All Sheets",
		ReadTime: "2 min read",
		Title:    "Offline Viewing & Recovery",
		Summary:  "Cached screens show an X-style offline banner with Retry, uncached views display offline recovery cards, and reconnect reloads automatically.",
		Bullets: []string{
			"Saved data stays scoped locally per active account.",
			"No misleading empty screens when disconnected from Wi-Fi or mobile data.",
		},
		Privacy: "Cached local records clear automatically when you remove an account on your device.",
	},
	{
		Slug:     "about",
		Category: "Account & Settings",
		InApp:    "Settings → About Billboard",
		ReadTime: "2 min read",
		Title:    "About Billboard & AlphaCloudes",
		Summary:  "Billboard is built by AlphaCloudes for fast, expressive 24-hour updates and private two-way connections via Bells.",
		Bullets: []string{
			"Main Website: https://billboard.alphacloudes.com",
			"Official Help Center: https://help.billboard.alphacloudes.com",
			"Offline-first Android experience backed by Go and Erlang/OTP.",
		},
		Privacy: "Designed with privacy-first defaults and zero public storage of personal statuses on the web.",
	},
}

var aliasMap = map[string]string{
	"audience-privacy":      "status-privacy",
	"accounts":              "linked-accounts",
	"activity-and-insights": "status-insights",
}

var topicMap = func() map[string]HelpTopic {
	m := make(map[string]HelpTopic, len(topics))
	for _, t := range topics {
		m[t.Slug] = t
	}
	return m
}()
