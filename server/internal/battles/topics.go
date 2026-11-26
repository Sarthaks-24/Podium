package battles

// Topic is one entry of the fixed topic list an organiser tags a problem
// with and a host picks for a room. IDs are stored in problems.battle_topics
// and battle_rooms.topics, so they never change once released.
type Topic struct {
	ID   string
	Name string
}

// Topics is the fixed list, in display order.
var Topics = []Topic{
	{"arrays", "Arrays"},
	{"strings", "Strings"},
	{"math", "Math"},
	{"greedy", "Greedy"},
	{"sorting", "Sorting"},
	{"binary-search", "Binary search"},
	{"two-pointers", "Two pointers"},
	{"hashing", "Hashing"},
	{"stacks-queues", "Stacks and queues"},
	{"recursion", "Recursion"},
	{"graphs", "Graphs"},
	{"trees", "Trees"},
	{"dynamic-programming", "Dynamic programming"},
	{"bit-manipulation", "Bit manipulation"},
}

// ValidTopic reports whether id is the ID of a topic in Topics.
func ValidTopic(id string) bool {
	for _, t := range Topics {
		if t.ID == id {
			return true
		}
	}
	return false
}
