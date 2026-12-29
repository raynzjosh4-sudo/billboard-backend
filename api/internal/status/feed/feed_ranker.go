package statusfeed

import (
	"sort"
	"strings"
)

func computeReasonLabel(
	item FeedStatusItem,
	viewerCountry, authorCountry, authorLoc string,
	isFollowing, fromContacts bool,
	mutualCount int,
	interests map[string]bool,
) string {
	topic := strings.ToLower(strings.TrimSpace(item.Topic))
	switch {
	case fromContacts:
		return "From your contacts"
	case isFollowing:
		return "Following"
	case mutualCount > 0:
		return "Mutual friends"
	case topic != "" && interests[topic]:
		return "Because you follow " + strings.ToUpper(topic[:1]) + topic[1:]
	case item.DistributionStage == "cross_region":
		return "Trending worldwide"
	case viewerCountry != "" && authorCountry == viewerCountry && authorLoc != "":
		return "Popular in " + authorLoc
	case viewerCountry != "" && authorCountry == viewerCountry:
		return "Nearby"
	default:
		return ""
	}
}

func computePriorityTier(g FeedAuthorGroup, viewerCountry string, interests map[string]bool) int {
	if g.AllViewed {
		return 5
	}
	hasTopicMatch := false
	for _, st := range g.Statuses {
		if t := strings.ToLower(strings.TrimSpace(st.Topic)); t != "" && interests[t] {
			hasTopicMatch = true
			break
		}
	}
	switch {
	case g.FromContacts && g.IsFollowing:
		return 0
	case g.IsFollowing:
		return 1
	case g.FromContacts || g.MutualCount > 0:
		return 2
	case hasTopicMatch || (viewerCountry != "" && g.CountryCode == viewerCountry):
		return 3
	default:
		return 4
	}
}

func sortFeedGroups(groups []FeedAuthorGroup, tab string) {
	sort.Slice(groups, func(i, j int) bool {
		if tab == "trending" {
			if groups[i].AllViewed != groups[j].AllViewed {
				return !groups[i].AllViewed
			}
			si := totalEngagement(groups[i])
			sj := totalEngagement(groups[j])
			if si != sj {
				return si > sj
			}
			return groups[i].LatestAt.After(groups[j].LatestAt)
		}
		if groups[i].PriorityTier != groups[j].PriorityTier {
			return groups[i].PriorityTier < groups[j].PriorityTier
		}
		if groups[i].PriorityTier < 5 && groups[i].IsAgent != groups[j].IsAgent {
			return !groups[i].IsAgent
		}
		return groups[i].LatestAt.After(groups[j].LatestAt)
	})
}

func totalEngagement(g FeedAuthorGroup) int {
	total := 0
	for _, st := range g.Statuses {
		total += st.ViewsCount + st.ReactionsCount*3 + st.CommentsCount*4
	}
	return total
}
