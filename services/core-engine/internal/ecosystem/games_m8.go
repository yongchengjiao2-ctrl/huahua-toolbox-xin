package ecosystem

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// ============================================================================
// 1. Doudizhu Engine (三人联机/人机斗地主 · Matches DdzStore.cs & DdzRules)
// ============================================================================
//
// Card Encoding (1..54):
//   1..52:  suit = (card-1)/13 (0:♠, 1:♥, 2:♣, 3:♦), rankIdx = (card-1)%13
//           rankIdx 0..12 => 3(0), 4(1), 5(2), 6(3), 7(4), 8(5), 9(6), 10(7), J(8), Q(9), K(10), A(11), 2(12)
//   53:     小王 (rankIdx = 13)
//   54:     大王 (rankIdx = 14)

type DdzPattern struct {
	Type     string `json:"type"`     // single | pair | trio | trio_single | trio_pair | seq_single | seq_pair | airplane | airplane_single | airplane_pair | four_two_single | four_two_pair | bomb | rocket
	Strength int    `json:"strength"` // primary rank strength 0..14 (100 for rocket)
	Len      int    `json:"len"`
	Label    string `json:"label"`
}

func DdzCardRank(card int) int {
	if card == 53 {
		return 13
	}
	if card == 54 {
		return 14
	}
	if card < 1 || card > 52 {
		return -1
	}
	return (card - 1) % 13
}

func DdzCardLabel(card int) string {
	if card == 53 {
		return "小王"
	}
	if card == 54 {
		return "大王"
	}
	if card < 1 || card > 52 {
		return "?"
	}
	suits := []string{"♠", "♥", "♣", "♦"}
	ranks := []string{"3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K", "A", "2"}
	return suits[(card-1)/13] + ranks[(card-1)%13]
}

func sortDdzHand(cards []int) {
	sort.Slice(cards, func(i, j int) bool {
		ri, rj := DdzCardRank(cards[i]), DdzCardRank(cards[j])
		if ri != rj {
			return ri > rj // descending rank in player's hand (W, w, 2, A, K ... 3)
		}
		return cards[i] < cards[j]
	})
}

func isConsecutiveRanks(ranks []int) bool {
	if len(ranks) < 2 {
		return false
	}
	sorted := append([]int(nil), ranks...)
	sort.Ints(sorted)
	for _, r := range sorted {
		// 2 (12), 小王 (13), 大王 (14) can NEVER appear in straights/consecutive pairs/airplanes!
		if r >= 12 || r < 0 {
			return false
		}
	}
	for i := 1; i < len(sorted); i++ {
		if sorted[i] != sorted[i-1]+1 {
			return false
		}
	}
	return true
}

// ClassifyDdzCards validates a played card set and returns its canonical DdzPattern (or nil if illegal).
func ClassifyDdzCards(cards []int) *DdzPattern {
	n := len(cards)
	if n == 0 || n > 20 {
		return nil
	}
	seen := make(map[int]bool, n)
	counts := make(map[int]int)
	for _, c := range cards {
		r := DdzCardRank(c)
		if r < 0 || seen[c] {
			return nil
		}
		seen[c] = true
		counts[r]++
	}

	// 1. Rocket (双王王炸)
	if n == 2 && counts[13] == 1 && counts[14] == 1 {
		return &DdzPattern{Type: "rocket", Strength: 100, Len: 2, Label: "王炸"}
	}

	var singles, pairs, trios, quads []int
	for r, cnt := range counts {
		switch cnt {
		case 1:
			singles = append(singles, r)
		case 2:
			pairs = append(pairs, r)
		case 3:
			trios = append(trios, r)
		case 4:
			quads = append(quads, r)
		}
	}
	sort.Ints(singles)
	sort.Ints(pairs)
	sort.Ints(trios)
	sort.Ints(quads)

	switch {
	case n == 1:
		return &DdzPattern{Type: "single", Strength: singles[0], Len: 1, Label: "单张"}

	case n == 2 && len(pairs) == 1:
		return &DdzPattern{Type: "pair", Strength: pairs[0], Len: 2, Label: "对子"}

	case n == 3 && len(trios) == 1:
		return &DdzPattern{Type: "trio", Strength: trios[0], Len: 3, Label: "三不带"}

	case n == 4 && len(quads) == 1:
		return &DdzPattern{Type: "bomb", Strength: quads[0], Len: 4, Label: "炸弹"}

	case n == 4 && len(trios) == 1 && len(singles) == 1:
		return &DdzPattern{Type: "trio_single", Strength: trios[0], Len: 4, Label: "三带一"}

	case n == 5 && len(trios) == 1 && len(pairs) == 1:
		return &DdzPattern{Type: "trio_pair", Strength: trios[0], Len: 5, Label: "三带一对"}

	case n == 6 && len(quads) == 1 && !(counts[13] == 1 && counts[14] == 1):
		return &DdzPattern{Type: "four_two_single", Strength: quads[0], Len: 6, Label: "四带二"}

	case n == 8 && len(quads) == 1 && len(pairs) == 2:
		return &DdzPattern{Type: "four_two_pair", Strength: quads[0], Len: 8, Label: "四带两对"}

	case n >= 5 && len(singles) == n && isConsecutiveRanks(singles):
		return &DdzPattern{Type: "seq_single", Strength: singles[len(singles)-1], Len: n, Label: "顺子"}

	case n >= 6 && n%2 == 0 && len(pairs) == n/2 && isConsecutiveRanks(pairs):
		return &DdzPattern{Type: "seq_pair", Strength: pairs[len(pairs)-1], Len: n, Label: "连对"}
	}

	// Airplane (飞机不带 / 飞机带单 / 飞机带对)
	if len(trios) >= 2 {
		// Find longest consecutive run of trios < 12
		var validTrios []int
		for _, r := range trios {
			if r < 12 {
				validTrios = append(validTrios, r)
			}
		}
		// Check exact airplane lengths k >= 2
		for k := len(validTrios); k >= 2; k-- {
			for start := 0; start+k <= len(validTrios); start++ {
				sub := validTrios[start : start+k]
				if !isConsecutiveRanks(sub) {
					continue
				}
				if n == 3*k {
					return &DdzPattern{Type: "airplane", Strength: sub[k-1], Len: n, Label: "飞机"}
				}
				if n == 4*k {
					return &DdzPattern{Type: "airplane_single", Strength: sub[k-1], Len: n, Label: "飞机带单"}
				}
				if n == 5*k && len(pairs) == k && len(singles) == 0 && len(quads) == 0 && len(trios) == k {
					return &DdzPattern{Type: "airplane_pair", Strength: sub[k-1], Len: n, Label: "飞机带对"}
				}
			}
		}
	}

	return nil
}

// BeatsDdz returns true if play is a legal combination that strictly beats prev (or prev is empty).
func BeatsDdz(play, prev []int) bool {
	pa := ClassifyDdzCards(play)
	if pa == nil {
		return false
	}
	if len(prev) == 0 {
		return true
	}
	pb := ClassifyDdzCards(prev)
	if pb == nil {
		return false
	}
	if pb.Type == "rocket" {
		return false
	}
	if pa.Type == "rocket" {
		return true
	}
	if pa.Type == "bomb" && pb.Type != "bomb" {
		return true
	}
	return pa.Type == pb.Type && pa.Len == pb.Len && pa.Strength > pb.Strength
}

// HintDdz computes the smart lowest-cost playable card combination from hand that beats prev.
func HintDdz(hand []int, prev []int) []int {
	if len(hand) == 0 {
		return []int{}
	}
	byRank := make(map[int][]int)
	for _, c := range hand {
		r := DdzCardRank(c)
		if r >= 0 {
			byRank[r] = append(byRank[r], c)
		}
	}
	var ranksAsc []int
	for r := range byRank {
		sort.Ints(byRank[r])
		ranksAsc = append(ranksAsc, r)
	}
	sort.Ints(ranksAsc)

	// Free lead (prev is empty): prefer playing whole hand if valid, else lowest single/pair/trio
	if len(prev) == 0 {
		if ClassifyDdzCards(hand) != nil {
			cp := append([]int(nil), hand...)
			return cp
		}
		lowest := ranksAsc[0]
		grp := byRank[lowest]
		if len(grp) == 3 {
			// Try trio_single if there is a single
			for _, r := range ranksAsc {
				if r != lowest && len(byRank[r]) == 1 {
					return []int{grp[0], grp[1], grp[2], byRank[r][0]}
				}
			}
			return append([]int(nil), grp[:3]...)
		}
		if len(grp) == 2 {
			return append([]int(nil), grp[:2]...)
		}
		return []int{grp[0]}
	}

	pb := ClassifyDdzCards(prev)
	if pb == nil || pb.Type == "rocket" {
		return []int{}
	}

	// 1. Try matching exact pattern type with higher strength (preferring non-bombs first!)
	switch pb.Type {
	case "single":
		for _, countPass := range []int{1, 2, 3} {
			for _, r := range ranksAsc {
				if r > pb.Strength && len(byRank[r]) == countPass {
					return []int{byRank[r][0]}
				}
			}
		}
	case "pair":
		for _, countPass := range []int{2, 3} {
			for _, r := range ranksAsc {
				if r > pb.Strength && len(byRank[r]) == countPass {
					return []int{byRank[r][0], byRank[r][1]}
				}
			}
		}
	case "trio":
		for _, r := range ranksAsc {
			if r > pb.Strength && len(byRank[r]) == 3 {
				return append([]int(nil), byRank[r][:3]...)
			}
		}
	case "trio_single":
		for _, r := range ranksAsc {
			if r > pb.Strength && len(byRank[r]) >= 3 && len(byRank[r]) < 4 {
				for _, kickerR := range ranksAsc {
					if kickerR != r && len(byRank[kickerR]) >= 1 && len(byRank[kickerR]) < 4 {
						return []int{byRank[r][0], byRank[r][1], byRank[r][2], byRank[kickerR][0]}
					}
				}
			}
		}
	case "trio_pair":
		for _, r := range ranksAsc {
			if r > pb.Strength && len(byRank[r]) == 3 {
				for _, pairR := range ranksAsc {
					if pairR != r && len(byRank[pairR]) >= 2 && len(byRank[pairR]) < 4 {
						return []int{byRank[r][0], byRank[r][1], byRank[r][2], byRank[pairR][0], byRank[pairR][1]}
					}
				}
			}
		}
	case "seq_single":
		k := pb.Len
		for maxR := pb.Strength + 1; maxR <= 11; maxR++ {
			startR := maxR - k + 1
			if startR < 0 {
				continue
			}
			var seq []int
			for r := startR; r <= maxR; r++ {
				if len(byRank[r]) == 0 {
					seq = nil
					break
				}
				seq = append(seq, byRank[r][0])
			}
			if len(seq) == k {
				return seq
			}
		}
	case "seq_pair":
		k := pb.Len / 2
		for maxR := pb.Strength + 1; maxR <= 11; maxR++ {
			startR := maxR - k + 1
			if startR < 0 {
				continue
			}
			var seq []int
			for r := startR; r <= maxR; r++ {
				if len(byRank[r]) < 2 {
					seq = nil
					break
				}
				seq = append(seq, byRank[r][0], byRank[r][1])
			}
			if len(seq) == pb.Len {
				return seq
			}
		}
	case "airplane", "airplane_single", "airplane_pair":
		unit := 3
		if pb.Type == "airplane_single" {
			unit = 4
		} else if pb.Type == "airplane_pair" {
			unit = 5
		}
		k := pb.Len / unit
		for maxR := pb.Strength + 1; maxR <= 11; maxR++ {
			startR := maxR - k + 1
			if startR < 0 {
				continue
			}
			var core []int
			usedR := make(map[int]bool)
			for r := startR; r <= maxR; r++ {
				if len(byRank[r]) < 3 {
					core = nil
					break
				}
				core = append(core, byRank[r][0], byRank[r][1], byRank[r][2])
				usedR[r] = true
			}
			if len(core) != 3*k {
				continue
			}
			if pb.Type == "airplane" {
				return core
			}
			if pb.Type == "airplane_single" {
				var wings []int
				for _, r := range ranksAsc {
					if usedR[r] {
						continue
					}
					for _, c := range byRank[r] {
						if len(wings) < k {
							wings = append(wings, c)
						}
					}
				}
				if len(wings) == k {
					cand := append(core, wings...)
					if BeatsDdz(cand, prev) {
						return cand
					}
				}
			} else if pb.Type == "airplane_pair" {
				var wings []int
				for _, r := range ranksAsc {
					if usedR[r] || len(byRank[r]) < 2 {
						continue
					}
					if len(wings) < 2*k {
						wings = append(wings, byRank[r][0], byRank[r][1])
					}
				}
				if len(wings) == 2*k {
					cand := append(core, wings...)
					if BeatsDdz(cand, prev) {
						return cand
					}
				}
			}
		}
	}

	// 2. Fallback to Bomb (炸弹)
	for _, r := range ranksAsc {
		if len(byRank[r]) == 4 {
			if pb.Type != "bomb" || r > pb.Strength {
				return append([]int(nil), byRank[r][:4]...)
			}
		}
	}

	// 3. Fallback to Rocket (王炸)
	if len(byRank[13]) == 1 && len(byRank[14]) == 1 {
		return []int{byRank[14][0], byRank[13][0]}
	}

	return []int{}
}

type DdzPlayer struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	IsBot       bool   `json:"isBot"`
	Ready       bool   `json:"ready"`
	Hand        []int  `json:"hand"`
	HandCount   int    `json:"handCount"`
	Shots       int    `json:"shots"`
	Delta       int    `json:"delta"`
	TotalScore  int    `json:"totalScore"`
}

type DdzRoom struct {
	ID            string       `json:"id"`
	Title         string       `json:"title"`
	HostUserID    string       `json:"hostUserId"`
	Phase         string       `json:"phase"` // waiting | bidding | playing | finished
	Round         int          `json:"round"`
	Revision      int          `json:"revision"`
	Turn          int          `json:"turn"`
	Landlord      int          `json:"landlord"`
	HighBid       int          `json:"highBid"`
	BidsCount     int          `json:"bidsCount"`
	RedealCount   int          `json:"redealCount"`
	Multiplier    int          `json:"multiplier"`
	LastSeat      int          `json:"lastSeat"`
	LastCards     []int        `json:"lastCards"`
	LastPattern   string       `json:"lastPattern,omitempty"`
	Passes        int          `json:"passes"`
	Bottom        []int        `json:"bottom"`
	Notice        string       `json:"notice"`
	Spring        bool         `json:"spring"`
	Players       []*DdzPlayer `json:"players"`
	UpdatedAt     time.Time    `json:"updatedAt"`
}

type DdzActRequest struct {
	RoomID string `json:"roomId"`
	Action string `json:"action"` // add_bots | ready | bid | play | pass | surrender | restart
	Bid    int    `json:"bid,omitempty"`
	Cards  []int  `json:"cards,omitempty"`
}

func cryptoShuffleDeck54() []int {
	deck := make([]int, 54)
	for i := 0; i < 54; i++ {
		deck[i] = i + 1
	}
	for i := 53; i > 0; i-- {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		var j int
		if err == nil {
			j = int(n.Int64())
		} else {
			j = int(time.Now().UnixNano()) % (i + 1)
		}
		deck[i], deck[j] = deck[j], deck[i]
	}
	return deck
}

func dealDdzRoomLocked(r *DdzRoom) {
	deck := cryptoShuffleDeck54()
	r.Round++
	r.Phase = "bidding"
	r.Turn = (r.Round - 1) % 3
	r.BidsCount = 0
	r.HighBid = 0
	r.Landlord = -1
	r.Multiplier = 1
	r.LastSeat = -1
	r.LastCards = []int{}
	r.LastPattern = ""
	r.Passes = 0
	r.Spring = false
	r.Bottom = append([]int(nil), deck[51:54]...)
	for i := 0; i < 3; i++ {
		hand := append([]int(nil), deck[i*17:(i+1)*17]...)
		sortDdzHand(hand)
		r.Players[i].Hand = hand
		r.Players[i].HandCount = len(hand)
		r.Players[i].Shots = 0
		r.Players[i].Delta = 0
	}
	r.Notice = fmt.Sprintf("第 %d 局已发牌，轮到 %s 叫地主（1/2/3分或不叫）", r.Round, r.Players[r.Turn].DisplayName)
}

func estimateBotBid(hand []int, currentHigh int) int {
	strength := 0
	for _, c := range hand {
		rk := DdzCardRank(c)
		if rk == 14 {
			strength += 4
		} else if rk == 13 {
			strength += 3
		} else if rk == 12 {
			strength += 2
		} else if rk == 11 {
			strength += 1
		}
	}
	want := 0
	if strength >= 9 {
		want = 3
	} else if strength >= 6 {
		want = 2
	} else if strength >= 4 {
		want = 1
	}
	if want > currentHigh {
		return want
	}
	return 0
}

func applyDdzBidLocked(r *DdzRoom, bid int) error {
	if bid < 0 || bid > 3 || (bid != 0 && bid <= r.HighBid) {
		return fmt.Errorf("%w: 叫分必须高于当前最高分(%d分)或选择不叫(0)", ErrEcoBadInput, r.HighBid)
	}
	curPlayer := r.Players[r.Turn]
	if bid == 0 {
		r.Notice = curPlayer.DisplayName + " 选择【不叫】"
	} else {
		r.Notice = fmt.Sprintf("%s 叫【%d 分】", curPlayer.DisplayName, bid)
		r.HighBid = bid
		r.Landlord = r.Turn
	}
	r.BidsCount++

	if bid == 3 || r.BidsCount >= 3 {
		if r.Landlord < 0 {
			r.RedealCount++
			if r.RedealCount >= 2 {
				// Prevent infinite redeal if all pass twice: assign seat 0 at 1 pt
				r.Landlord = 0
				r.HighBid = 1
			} else {
				dealDdzRoomLocked(r)
				r.Notice = "全员不叫，已自动重新洗牌发牌！"
				return nil
			}
		}
		r.RedealCount = 0
		r.Phase = "playing"
		r.Turn = r.Landlord
		ll := r.Players[r.Landlord]
		ll.Hand = append(ll.Hand, r.Bottom...)
		sortDdzHand(ll.Hand)
		ll.HandCount = len(ll.Hand)
		r.Notice = fmt.Sprintf("👑 %s 成为地主（底分 %d · 倍率 ×%d），请先出牌！", ll.DisplayName, r.HighBid, r.Multiplier)
	} else {
		r.Turn = (r.Turn + 1) % 3
	}
	return nil
}

func (s *Service) settleDdzLocked(r *DdzRoom, landlordWin, spring bool) {
	if r.Phase == "finished" {
		return
	}
	if spring {
		r.Multiplier *= 2
	}
	r.Spring = spring
	if r.HighBid <= 0 {
		r.HighBid = 1
	}
	for i := 0; i < 3; i++ {
		delta := r.HighBid * r.Multiplier
		if i == r.Landlord {
			delta *= 2
		}
		isWinner := (i == r.Landlord) == landlordWin
		if !isWinner {
			delta = -delta
		}
		r.Players[i].Delta = delta
		r.Players[i].TotalScore += delta
		r.Players[i].Ready = r.Players[i].IsBot
		if !r.Players[i].IsBot && delta > 0 {
			_, _ = s.recordGameScoreLocked(Actor{UserID: r.Players[i].UserID, DisplayName: r.Players[i].DisplayName}, "doudizhu", r.Players[i].TotalScore+100, r.Multiplier)
		}
	}
	r.Phase = "finished"
	winSide := "农民阵营获胜"
	if landlordWin {
		winSide = "地主获胜"
	}
	if spring {
		winSide += " · 春天 ×2！"
	}
	r.Notice = fmt.Sprintf("🎉 本局结算：%s（最终倍率 ×%d）", winSide, r.Multiplier)
}

func (s *Service) applyDdzPlayLocked(r *DdzRoom, cards []int) error {
	p := r.Players[r.Turn]
	isFreeLead := len(r.LastCards) == 0 || r.LastSeat == r.Turn

	if len(cards) == 0 {
		if isFreeLead {
			return fmt.Errorf("%w: 本轮首家控牌必须出牌，不能选择不要", ErrEcoBadInput)
		}
		r.Passes++
		r.Notice = p.DisplayName + "：不要"
		if r.Passes >= 2 {
			r.LastCards = []int{}
			r.LastSeat = -1
			r.LastPattern = ""
			r.Passes = 0
		}
		r.Turn = (r.Turn + 1) % 3
		return nil
	}

	// Verify ownership & uniqueness
	handMap := make(map[int]bool, len(p.Hand))
	for _, hc := range p.Hand {
		handMap[hc] = true
	}
	seen := make(map[int]bool, len(cards))
	for _, c := range cards {
		if seen[c] || !handMap[c] {
			return fmt.Errorf("%w: 只能打出自己手中的有效手牌", ErrEcoBadInput)
		}
		seen[c] = true
	}

	prev := r.LastCards
	if isFreeLead {
		prev = nil
	}
	if !BeatsDdz(cards, prev) {
		return fmt.Errorf("%w: 出牌不符合斗地主牌型规则或未能压过上家", ErrEcoBadInput)
	}
	pat := ClassifyDdzCards(cards)

	// Remove played cards from hand
	var nextHand []int
	for _, hc := range p.Hand {
		if !seen[hc] {
			nextHand = append(nextHand, hc)
		}
	}
	p.Hand = nextHand
	p.HandCount = len(nextHand)
	p.Shots++

	sortedPlayed := append([]int(nil), cards...)
	sortDdzHand(sortedPlayed)
	r.LastCards = sortedPlayed
	r.LastSeat = r.Turn
	r.LastPattern = pat.Label
	r.Passes = 0
	if pat.Type == "bomb" || pat.Type == "rocket" {
		r.Multiplier *= 2
	}
	r.Notice = fmt.Sprintf("%s 打出【%s】", p.DisplayName, pat.Label)

	if len(p.Hand) == 0 {
		landlordWin := r.Turn == r.Landlord
		spring := false
		if landlordWin {
			spring = true
			for idx, pl := range r.Players {
				if idx != r.Landlord && pl.Shots > 0 {
					spring = false
					break
				}
			}
		} else if r.Landlord >= 0 && r.Players[r.Landlord].Shots == 1 {
			spring = true
		}
		s.settleDdzLocked(r, landlordWin, spring)
		return nil
	}

	r.Turn = (r.Turn + 1) % 3
	return nil
}

func (s *Service) advanceDdzBotsLocked(r *DdzRoom) {
	for guard := 0; guard < 80; guard++ {
		if r.Phase != "bidding" && r.Phase != "playing" {
			return
		}
		if r.Turn < 0 || r.Turn >= len(r.Players) || !r.Players[r.Turn].IsBot {
			return
		}
		bot := r.Players[r.Turn]
		if r.Phase == "bidding" {
			bid := estimateBotBid(bot.Hand, r.HighBid)
			_ = applyDdzBidLocked(r, bid)
		} else {
			prev := r.LastCards
			if len(r.LastCards) == 0 || r.LastSeat == r.Turn {
				prev = nil
			}
			hint := HintDdz(bot.Hand, prev)
			_ = s.applyDdzPlayLocked(r, hint)
		}
	}
}

func maskDdzRoomForActor(r *DdzRoom, userID string) *DdzRoom {
	cp := cloneEco(r)
	showAll := cp.Phase == "finished"
	if cp.Phase != "playing" && cp.Phase != "finished" {
		cp.Bottom = []int{}
	}
	for _, p := range cp.Players {
		p.HandCount = len(p.Hand)
		if !showAll && p.UserID != userID {
			p.Hand = []int{}
		}
	}
	return cp
}

func (s *Service) ListDdzRooms(actor Actor) []*DdzRoom {
	uid := defaultStrE(actor.UserID, "local-admin")
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*DdzRoom
	for _, rm := range s.data.DdzRooms {
		if rm != nil {
			out = append(out, maskDdzRoomForActor(rm, uid))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) CreateDdzRoom(actor Actor, title string, withBots bool) (*DdzRoom, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	disp := defaultStrE(actor.DisplayName, uid)
	roomTitle := defaultStrE(title, disp+" 的斗地主牌桌")

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	rm := &DdzRoom{
		ID:         "ddz_" + randHex(5),
		Title:      roomTitle,
		HostUserID: uid,
		Phase:      "waiting",
		Landlord:   -1,
		LastSeat:   -1,
		Multiplier: 1,
		LastCards:  []int{},
		Bottom:     []int{},
		Notice:     "等待 3 位玩家加入或点击「AI 机器人补位」立即开局",
		Players: []*DdzPlayer{
			{UserID: uid, DisplayName: disp, Ready: true, Hand: []int{}},
		},
		UpdatedAt: now,
	}
	if withBots {
		rm.Players = append(rm.Players,
			&DdzPlayer{UserID: "bot_orange", DisplayName: "🐱 花花机器人·小橘", IsBot: true, Ready: true, Hand: []int{}},
			&DdzPlayer{UserID: "bot_whale", DisplayName: "🐋 花花机器人·鲸鱼娘", IsBot: true, Ready: true, Hand: []int{}},
		)
		dealDdzRoomLocked(rm)
		s.advanceDdzBotsLocked(rm)
	}

	s.data.DdzRooms[rm.ID] = rm
	_ = s.saveLocked()
	return maskDdzRoomForActor(rm, uid), nil
}

func (s *Service) JoinDdzRoom(actor Actor, roomID string) (*DdzRoom, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	disp := defaultStrE(actor.DisplayName, uid)

	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.data.DdzRooms[strings.TrimSpace(roomID)]
	if !ok || rm == nil {
		return nil, ErrEcoNotFound
	}
	for _, p := range rm.Players {
		if p.UserID == uid {
			return maskDdzRoomForActor(rm, uid), nil
		}
	}
	if rm.Phase != "waiting" && rm.Phase != "finished" {
		return nil, fmt.Errorf("%w: 当前牌局正在进行中", ErrEcoBadInput)
	}
	// Replace an AI bot if table has 3 players and at least one bot
	if len(rm.Players) >= 3 {
		replaced := false
		for i, p := range rm.Players {
			if p.IsBot {
				rm.Players[i] = &DdzPlayer{UserID: uid, DisplayName: disp, Ready: false, Hand: []int{}}
				replaced = true
				break
			}
		}
		if !replaced {
			return nil, fmt.Errorf("%w: 斗地主房间已满（3人）", ErrEcoBadInput)
		}
	} else {
		rm.Players = append(rm.Players, &DdzPlayer{UserID: uid, DisplayName: disp, Ready: false, Hand: []int{}})
	}
	rm.Revision++
	rm.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return maskDdzRoomForActor(rm, uid), nil
}

func (s *Service) ActDdzRoom(actor Actor, req DdzActRequest) (*DdzRoom, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	s.mu.Lock()
	defer s.mu.Unlock()

	rm, ok := s.data.DdzRooms[strings.TrimSpace(req.RoomID)]
	if !ok || rm == nil {
		return nil, ErrEcoNotFound
	}
	seat := -1
	for i, p := range rm.Players {
		if p.UserID == uid {
			seat = i
			break
		}
	}
	if seat < 0 {
		return nil, fmt.Errorf("%w: 您尚未加入该斗地主牌桌", ErrEcoForbidden)
	}

	act := strings.ToLower(strings.TrimSpace(req.Action))
	switch act {
	case "add_bots":
		if rm.Phase != "waiting" && rm.Phase != "finished" {
			return nil, fmt.Errorf("%w: 对局进行中无需补位", ErrEcoBadInput)
		}
		botNames := []string{"🐱 花花机器人·小橘", "🐋 花花机器人·鲸鱼娘"}
		for len(rm.Players) < 3 {
			idx := len(rm.Players) - 1
			if idx < 0 || idx >= len(botNames) {
				idx = 0
			}
			rm.Players = append(rm.Players, &DdzPlayer{
				UserID:      fmt.Sprintf("bot_%d", len(rm.Players)),
				DisplayName: botNames[idx],
				IsBot:       true,
				Ready:       true,
				Hand:        []int{},
			})
		}
		for _, p := range rm.Players {
			p.Ready = true
		}
		dealDdzRoomLocked(rm)
		s.advanceDdzBotsLocked(rm)

	case "ready", "restart":
		if rm.Phase != "waiting" && rm.Phase != "finished" {
			return nil, fmt.Errorf("%w: 对局正在进行中", ErrEcoBadInput)
		}
		rm.Players[seat].Ready = true
		allReady := len(rm.Players) == 3
		for _, p := range rm.Players {
			if p.IsBot {
				p.Ready = true
			}
			if !p.Ready {
				allReady = false
			}
		}
		if allReady {
			dealDdzRoomLocked(rm)
			s.advanceDdzBotsLocked(rm)
		} else {
			rm.Notice = fmt.Sprintf("%s 已准备，等待其余玩家准备…", rm.Players[seat].DisplayName)
		}

	case "bid":
		if rm.Phase != "bidding" {
			return nil, fmt.Errorf("%w: 当前不在叫地主阶段", ErrEcoBadInput)
		}
		if rm.Turn != seat {
			return nil, fmt.Errorf("%w: 还没轮到您叫分", ErrEcoBadInput)
		}
		if err := applyDdzBidLocked(rm, req.Bid); err != nil {
			return nil, err
		}
		s.advanceDdzBotsLocked(rm)

	case "play":
		if rm.Phase != "playing" {
			return nil, fmt.Errorf("%w: 当前不在出牌阶段", ErrEcoBadInput)
		}
		if rm.Turn != seat {
			return nil, fmt.Errorf("%w: 还没轮到您出牌", ErrEcoBadInput)
		}
		if err := s.applyDdzPlayLocked(rm, req.Cards); err != nil {
			return nil, err
		}
		s.advanceDdzBotsLocked(rm)

	case "pass":
		if rm.Phase != "playing" || rm.Turn != seat {
			return nil, fmt.Errorf("%w: 当前不能执行不要操作", ErrEcoBadInput)
		}
		if err := s.applyDdzPlayLocked(rm, nil); err != nil {
			return nil, err
		}
		s.advanceDdzBotsLocked(rm)

	case "surrender":
		if rm.Phase != "playing" {
			return nil, fmt.Errorf("%w: 出牌开始后才可认输结算", ErrEcoBadInput)
		}
		s.settleDdzLocked(rm, seat != rm.Landlord, false)

	default:
		return nil, fmt.Errorf("%w: 未知操作 %s", ErrEcoBadInput, req.Action)
	}

	rm.Revision++
	rm.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return maskDdzRoomForActor(rm, uid), nil
}

func (s *Service) HintDdzForActor(actor Actor, roomID string) ([]int, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	s.mu.RLock()
	defer s.mu.RUnlock()
	rm, ok := s.data.DdzRooms[strings.TrimSpace(roomID)]
	if !ok || rm == nil {
		return nil, ErrEcoNotFound
	}
	for i, p := range rm.Players {
		if p.UserID == uid {
			if rm.Phase != "playing" {
				return []int{}, nil
			}
			prev := rm.LastCards
			if len(rm.LastCards) == 0 || rm.LastSeat == i {
				prev = nil
			}
			return HintDdz(p.Hand, prev), nil
		}
	}
	return nil, ErrEcoForbidden
}

// ============================================================================
// 2. Multiplayer / AI Monopoly Board Game (board-monopoly · BoardGameWindow.cs)
// ============================================================================

type MonopolyTile struct {
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // start | estate | chance | tax | rest
	ColorGroup  string `json:"colorGroup,omitempty"`
	Price       int    `json:"price,omitempty"`
	BaseRent    int    `json:"baseRent,omitempty"`
	CurrentRent int    `json:"currentRent,omitempty"`
	OwnerSeat   int    `json:"ownerSeat"` // -1 = unowned
	Level       int    `json:"level"`     // 0=空地, 1=一栋房, 2=两栋房, 3=旗舰大厦
}

// CalcMonopolyTileRent computes the canonical rent for an estate tile: BaseRent * (1 + Level).
func CalcMonopolyTileRent(tile *MonopolyTile) int {
	if tile == nil || tile.Kind != "estate" || tile.BaseRent <= 0 {
		return 0
	}
	lvl := tile.Level
	if lvl < 0 {
		lvl = 0
	}
	return tile.BaseRent * (1 + lvl)
}

type MonopolyPlayer struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	IsBot       bool   `json:"isBot"`
	Position    int    `json:"position"`
	Cash        int    `json:"cash"`
	NetWorth    int    `json:"netWorth"`
	Bankrupt    bool   `json:"bankrupt"`
	Color       string `json:"color"`
}

type MonopolyRoom struct {
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	GroupName     string            `json:"groupName"`
	HostUserID    string            `json:"hostUserId"`
	Status        string            `json:"status"` // waiting | playing | finished
	Revision      int               `json:"revision"`
	Started       bool              `json:"started"`
	Finished      bool              `json:"finished"`
	Settled       bool              `json:"settled"`
	Turn          int               `json:"turn"`
	RoundCount    int               `json:"roundCount"`
	PendingAction string            `json:"pendingAction"` // "" | "buy" | "upgrade"
	LastDice      [2]int            `json:"lastDice"`
	LastMoveLog   string            `json:"lastMoveLog"`
	WinnerUserID  string            `json:"winnerUserId,omitempty"`
	WinnerName    string            `json:"winnerName,omitempty"`
	Players       []*MonopolyPlayer `json:"players"`
	Tiles         []*MonopolyTile   `json:"tiles"`
	UpdatedAt     time.Time         `json:"updatedAt"`
}

func buildStudioMonopolyBoard() []*MonopolyTile {
	specs := []MonopolyTile{
		{Index: 0, Name: "起点·发薪日", Kind: "start"},
		{Index: 1, Name: "分镜工坊", Kind: "estate", ColorGroup: "#16a34a", Price: 120, BaseRent: 28, OwnerSeat: -1},
		{Index: 2, Name: "剧本策划室", Kind: "estate", ColorGroup: "#16a34a", Price: 140, BaseRent: 34, OwnerSeat: -1},
		{Index: 3, Name: "灵感机会卡", Kind: "chance", OwnerSeat: -1},
		{Index: 4, Name: "VoxCPM配音棚", Kind: "estate", ColorGroup: "#0284c7", Price: 180, BaseRent: 44, OwnerSeat: -1},
		{Index: 5, Name: "下午茶休息区", Kind: "rest", OwnerSeat: -1},
		{Index: 6, Name: "花花粗剪中心", Kind: "estate", ColorGroup: "#0284c7", Price: 200, BaseRent: 50, OwnerSeat: -1},
		{Index: 7, Name: "Seedance动作棚", Kind: "estate", ColorGroup: "#7c3aed", Price: 240, BaseRent: 62, OwnerSeat: -1},
		{Index: 8, Name: "剧集命运卡", Kind: "chance", OwnerSeat: -1},
		{Index: 9, Name: "831生视频矩阵", Kind: "estate", ColorGroup: "#7c3aed", Price: 260, BaseRent: 68, OwnerSeat: -1},
		{Index: 10, Name: "红果爆款广场", Kind: "rest", OwnerSeat: -1},
		{Index: 11, Name: "影策无限画布城", Kind: "estate", ColorGroup: "#d97706", Price: 300, BaseRent: 80, OwnerSeat: -1},
		{Index: 12, Name: "算力维护税", Kind: "tax", Price: 120, OwnerSeat: -1},
		{Index: 13, Name: "剪映草稿研究院", Kind: "estate", ColorGroup: "#d97706", Price: 320, BaseRent: 88, OwnerSeat: -1},
		{Index: 14, Name: "海外漫剧出海港", Kind: "estate", ColorGroup: "#dc2626", Price: 360, BaseRent: 98, OwnerSeat: -1},
		{Index: 15, Name: "爆款机会卡", Kind: "chance", OwnerSeat: -1},
		{Index: 16, Name: "NAS存储数据塔", Kind: "estate", ColorGroup: "#dc2626", Price: 380, BaseRent: 108, OwnerSeat: -1},
		{Index: 17, Name: "审片IMAX放映厅", Kind: "estate", ColorGroup: "#0f766e", Price: 420, BaseRent: 120, OwnerSeat: -1},
		{Index: 18, Name: "年度分红事件", Kind: "chance", OwnerSeat: -1},
		{Index: 19, Name: "花花旗舰总部大厦", Kind: "estate", ColorGroup: "#0f766e", Price: 480, BaseRent: 145, OwnerSeat: -1},
	}
	out := make([]*MonopolyTile, len(specs))
	for i := range specs {
		cp := specs[i]
		if cp.Kind != "estate" {
			cp.OwnerSeat = -1
		}
		cp.CurrentRent = CalcMonopolyTileRent(&cp)
		out[i] = &cp
	}
	return out
}

func syncMonopolyRoomDerivedFieldsLocked(rm *MonopolyRoom) {
	if rm == nil {
		return
	}
	for _, t := range rm.Tiles {
		if t != nil {
			t.CurrentRent = CalcMonopolyTileRent(t)
		}
	}
	recomputeMonopolyNetWorth(rm)
	switch {
	case rm.Finished:
		rm.Status = "finished"
	case rm.Started:
		rm.Status = "playing"
	default:
		rm.Status = "waiting"
	}
}

func rollDicePair() (int, int) {
	r1, _ := rand.Int(rand.Reader, big.NewInt(6))
	r2, _ := rand.Int(rand.Reader, big.NewInt(6))
	d1, d2 := 1, 1
	if r1 != nil {
		d1 = int(r1.Int64()) + 1
	}
	if r2 != nil {
		d2 = int(r2.Int64()) + 1
	}
	return d1, d2
}

func recomputeMonopolyNetWorth(rm *MonopolyRoom) {
	for i, p := range rm.Players {
		worth := p.Cash
		for _, t := range rm.Tiles {
			if t.OwnerSeat == i {
				worth += t.Price + t.Level*100
			}
		}
		p.NetWorth = worth
	}
}

func advanceMonopolyTurnLocked(rm *MonopolyRoom) {
	aliveCount := 0
	lastAlive := -1
	for i, p := range rm.Players {
		if !p.Bankrupt {
			aliveCount++
			lastAlive = i
		}
	}
	if aliveCount <= 1 && lastAlive >= 0 {
		rm.Finished = true
		rm.Status = "finished"
		rm.PendingAction = ""
		rm.WinnerUserID = rm.Players[lastAlive].UserID
		rm.WinnerName = rm.Players[lastAlive].DisplayName
		rm.LastMoveLog += fmt.Sprintf(" 🏆 %s 成为最后未破产赢家！", rm.WinnerName)
		return
	}
	if rm.RoundCount >= 30 {
		// Cap marathon games by crowning richest net-worth player
		bestIdx := 0
		for i := 1; i < len(rm.Players); i++ {
			if rm.Players[i].NetWorth > rm.Players[bestIdx].NetWorth {
				bestIdx = i
			}
		}
		rm.Finished = true
		rm.Status = "finished"
		rm.PendingAction = ""
		rm.WinnerUserID = rm.Players[bestIdx].UserID
		rm.WinnerName = rm.Players[bestIdx].DisplayName
		rm.LastMoveLog += fmt.Sprintf(" 🏆 30回合结束，资产冠军：%s（总资产 %d 金币）！", rm.WinnerName, rm.Players[bestIdx].NetWorth)
		return
	}

	n := len(rm.Players)
	wrapped := false
	for step := 1; step <= n; step++ {
		next := (rm.Turn + step) % n
		if rm.Turn+step >= n && !wrapped {
			rm.RoundCount++
			wrapped = true
		}
		if !rm.Players[next].Bankrupt {
			rm.Turn = next
			return
		}
	}
}

func executeMonopolyStepLocked(rm *MonopolyRoom, seat int) {
	p := rm.Players[seat]
	d1, d2 := rollDicePair()
	rm.LastDice = [2]int{d1, d2}
	steps := d1 + d2
	oldPos := p.Position
	newPos := (oldPos + steps) % len(rm.Tiles)
	p.Position = newPos

	var logs []string
	logs = append(logs, fmt.Sprintf("%s 掷出 %d+%d=%d 点，到达【%s】", p.DisplayName, d1, d2, steps, rm.Tiles[newPos].Name))
	if oldPos+steps >= len(rm.Tiles) {
		p.Cash += 200
		logs = append(logs, "经过起点领取工资 +200 金币")
	}

	tile := rm.Tiles[newPos]
	rm.PendingAction = ""

	switch tile.Kind {
	case "estate":
		if tile.OwnerSeat < 0 {
			if p.Cash >= tile.Price {
				rm.PendingAction = "buy"
				logs = append(logs, fmt.Sprintf("空置地产（售价 %d 金币），可选择购买或跳过", tile.Price))
			} else {
				logs = append(logs, "现金不足购买该地产")
			}
		} else if tile.OwnerSeat == seat {
			if tile.Level < 3 && p.Cash >= 100 {
				rm.PendingAction = "upgrade"
				logs = append(logs, "回到自家地产，可花费 100 金币加盖房屋升级过路费")
			} else {
				logs = append(logs, "巡视自家满级地产")
			}
		} else {
			owner := rm.Players[tile.OwnerSeat]
			if !owner.Bankrupt {
				rent := CalcMonopolyTileRent(tile)
				paid := rent
				if p.Cash < paid {
					paid = p.Cash
					if paid < 0 {
						paid = 0
					}
				}
				p.Cash -= rent
				owner.Cash += paid
				logs = append(logs, fmt.Sprintf("向 %s 支付过路费 %d 金币", owner.DisplayName, rent))
			}
		}
	case "chance":
		evIdx := (d1 + d2 + rm.RoundCount) % 4
		switch evIdx {
		case 0:
			p.Cash += 160
			logs = append(logs, "🔥 红果短剧热度破6000万，获团队奖金 +160 金币！")
		case 1:
			p.Cash += 100
			logs = append(logs, "✨ 831 定时生视频全绿零返修，奖励 +100 金币！")
		case 2:
			p.Cash -= 80
			logs = append(logs, "☕ 请全组喝奶茶下午茶，支出 -80 金币")
		default:
			p.Cash += 120
			logs = append(logs, "🎬 审片工作台一次核验通过，奖励 +120 金币！")
		}
	case "tax":
		p.Cash -= tile.Price
		logs = append(logs, fmt.Sprintf("缴纳算力集群维护费 -%d 金币", tile.Price))
	case "rest":
		p.Cash += 50
		logs = append(logs, "在休息站补充元气 +50 金币")
	}

	if p.Cash < 0 {
		p.Bankrupt = true
		p.Cash = 0
		for _, t := range rm.Tiles {
			if t.OwnerSeat == seat {
				t.OwnerSeat = -1
				t.Level = 0
				t.CurrentRent = CalcMonopolyTileRent(t)
			}
		}
		rm.PendingAction = ""
		logs = append(logs, "💸 现金耗尽宣告破产，名下地产已收回公池")
	}

	syncMonopolyRoomDerivedFieldsLocked(rm)
	rm.LastMoveLog = strings.Join(logs, " · ")

	if rm.PendingAction == "" {
		advanceMonopolyTurnLocked(rm)
	}
}

func (s *Service) advanceMonopolyBotsLocked(rm *MonopolyRoom) {
	for guard := 0; guard < 40; guard++ {
		if !rm.Started || rm.Finished || rm.Turn < 0 || rm.Turn >= len(rm.Players) {
			return
		}
		bot := rm.Players[rm.Turn]
		if !bot.IsBot {
			return
		}
		if rm.PendingAction == "" {
			executeMonopolyStepLocked(rm, rm.Turn)
		}
		if rm.Finished {
			return
		}
		if rm.Turn < len(rm.Players) && rm.Players[rm.Turn].IsBot && rm.PendingAction != "" {
			tile := rm.Tiles[bot.Position]
			if rm.PendingAction == "buy" && bot.Cash >= tile.Price+120 {
				bot.Cash -= tile.Price
				tile.OwnerSeat = rm.Turn
				rm.LastMoveLog += fmt.Sprintf(" · %s 购入【%s】", bot.DisplayName, tile.Name)
			} else if rm.PendingAction == "upgrade" && bot.Cash >= 240 {
				bot.Cash -= 100
				tile.Level++
				tile.CurrentRent = CalcMonopolyTileRent(tile)
				rm.LastMoveLog += fmt.Sprintf(" · %s 升级【%s】至 Lv.%d（过路费 %d 金币）", bot.DisplayName, tile.Name, tile.Level, tile.CurrentRent)
			}
			rm.PendingAction = ""
			syncMonopolyRoomDerivedFieldsLocked(rm)
			advanceMonopolyTurnLocked(rm)
		}
	}
}

func (s *Service) recordMonopolyWinnerScoreLocked(rm *MonopolyRoom) {
	if rm == nil || !rm.Finished || rm.Settled {
		return
	}
	rm.Settled = true
	var winner *MonopolyPlayer
	if rm.WinnerUserID != "" {
		for _, p := range rm.Players {
			if p != nil && p.UserID == rm.WinnerUserID {
				winner = p
				break
			}
		}
	}
	if winner == nil && len(rm.Players) > 0 {
		winner = rm.Players[0]
		for _, p := range rm.Players[1:] {
			if p != nil && p.NetWorth > winner.NetWorth {
				winner = p
			}
		}
	}
	if winner != nil {
		rm.WinnerUserID = winner.UserID
		rm.WinnerName = winner.DisplayName
		if !winner.IsBot {
			_, _ = s.recordGameScoreLocked(Actor{UserID: winner.UserID, DisplayName: winner.DisplayName}, "board_monopoly", winner.NetWorth, maxIntE(1, rm.RoundCount))
		}
	}
}

func (s *Service) ListMonopolyRooms() []*MonopolyRoom {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*MonopolyRoom
	for _, rm := range s.data.MonopolyRooms {
		if rm != nil {
			cp := cloneEco(rm)
			syncMonopolyRoomDerivedFieldsLocked(cp)
			out = append(out, cp)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Service) CreateMonopolyRoom(actor Actor, title, groupName string, withBots bool) (*MonopolyRoom, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	disp := defaultStrE(actor.DisplayName, uid)
	colors := []string{"#16a34a", "#2563eb", "#ea580c", "#9333ea"}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	rm := &MonopolyRoom{
		ID:          "mono_" + randHex(5),
		Title:       defaultStrE(title, disp+" 的大富翁房间"),
		GroupName:   defaultStrE(groupName, "1组"),
		HostUserID:  uid,
		Status:      "waiting",
		Revision:    1,
		LastMoveLog: "房间已创建，可邀请同组伙伴加入或添加 AI 机器人立即开局",
		Players: []*MonopolyPlayer{
			{UserID: uid, DisplayName: disp, Cash: 1500, NetWorth: 1500, Color: colors[0]},
		},
		Tiles:     buildStudioMonopolyBoard(),
		UpdatedAt: now,
	}
	if withBots {
		rm.Players = append(rm.Players,
			&MonopolyPlayer{UserID: "mbot_1", DisplayName: "🐱 小橘经理", IsBot: true, Cash: 1500, NetWorth: 1500, Color: colors[1]},
			&MonopolyPlayer{UserID: "mbot_2", DisplayName: "🐋 鲸鱼娘总监", IsBot: true, Cash: 1500, NetWorth: 1500, Color: colors[2]},
		)
		rm.Started = true
		rm.Status = "playing"
		rm.RoundCount = 1
		rm.LastMoveLog = "大富翁对局开始！初始资金 1500 金币，请点击「🎲 掷双骰前进」。"
	}
	syncMonopolyRoomDerivedFieldsLocked(rm)
	s.data.MonopolyRooms[rm.ID] = rm
	_ = s.saveLocked()
	return cloneEco(rm), nil
}

func (s *Service) JoinMonopolyRoom(actor Actor, roomID string) (*MonopolyRoom, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	disp := defaultStrE(actor.DisplayName, uid)
	colors := []string{"#16a34a", "#2563eb", "#ea580c", "#9333ea"}

	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.data.MonopolyRooms[strings.TrimSpace(roomID)]
	if !ok || rm == nil {
		return nil, ErrEcoNotFound
	}
	for _, p := range rm.Players {
		if p.UserID == uid {
			syncMonopolyRoomDerivedFieldsLocked(rm)
			return cloneEco(rm), nil
		}
	}
	if rm.Started && !rm.Finished {
		return nil, fmt.Errorf("%w: 大富翁对局已开始", ErrEcoBadInput)
	}
	if len(rm.Players) >= 4 {
		return nil, fmt.Errorf("%w: 房间最多支持 4 名玩家", ErrEcoBadInput)
	}
	rm.Players = append(rm.Players, &MonopolyPlayer{
		UserID:      uid,
		DisplayName: disp,
		Cash:        1500,
		NetWorth:    1500,
		Color:       colors[len(rm.Players)%len(colors)],
	})
	rm.Revision++
	rm.UpdatedAt = time.Now()
	syncMonopolyRoomDerivedFieldsLocked(rm)
	_ = s.saveLocked()
	return cloneEco(rm), nil
}

func (s *Service) ActMonopolyRoom(actor Actor, roomID, action string) (*MonopolyRoom, error) {
	uid := defaultStrE(actor.UserID, "local-admin")
	colors := []string{"#16a34a", "#2563eb", "#ea580c", "#9333ea"}

	s.mu.Lock()
	defer s.mu.Unlock()
	rm, ok := s.data.MonopolyRooms[strings.TrimSpace(roomID)]
	if !ok || rm == nil {
		return nil, ErrEcoNotFound
	}
	seat := -1
	humanCount := 0
	for i, p := range rm.Players {
		if !p.IsBot {
			humanCount++
		}
		if p.UserID == uid {
			seat = i
		}
	}
	if seat < 0 {
		return nil, ErrEcoForbidden
	}

	act := strings.ToLower(strings.TrimSpace(action))
	switch act {
	case "add_bot":
		if rm.Started && !rm.Finished {
			return nil, fmt.Errorf("%w: 对局进行中不可添加机器人", ErrEcoBadInput)
		}
		if len(rm.Players) >= 4 {
			return nil, fmt.Errorf("%w: 房间已满（最多 4 名玩家）", ErrEcoBadInput)
		}
		rm.Players = append(rm.Players, &MonopolyPlayer{
			UserID:      fmt.Sprintf("mbot_%d", len(rm.Players)),
			DisplayName: fmt.Sprintf("🐾 伴侣机器人#%d", len(rm.Players)),
			IsBot:       true,
			Cash:        1500,
			NetWorth:    1500,
			Color:       colors[len(rm.Players)%len(colors)],
		})

	case "start":
		if rm.Started && !rm.Finished {
			return nil, fmt.Errorf("%w: 当前大富翁对局正在进行中，禁止中途强制重置", ErrEcoBadInput)
		}
		if rm.HostUserID != "" && rm.HostUserID != uid && !actor.IsAdmin {
			return nil, fmt.Errorf("%w: 仅房主或管理员可以开启或重开大富翁对局", ErrEcoForbidden)
		}
		if len(rm.Players) < 2 {
			rm.Players = append(rm.Players, &MonopolyPlayer{
				UserID:      "mbot_auto",
				DisplayName: "🐱 小橘经理",
				IsBot:       true,
				Cash:        1500,
				NetWorth:    1500,
				Color:       colors[1],
			})
		}
		rm.Tiles = buildStudioMonopolyBoard()
		for _, p := range rm.Players {
			p.Position = 0
			p.Cash = 1500
			p.NetWorth = 1500
			p.Bankrupt = false
		}
		rm.Started = true
		rm.Finished = false
		rm.Settled = false
		rm.Status = "playing"
		rm.Turn = 0
		rm.RoundCount = 1
		rm.PendingAction = ""
		rm.WinnerUserID = ""
		rm.WinnerName = ""
		rm.LastMoveLog = "新的一局大富翁已开始！"
		s.advanceMonopolyBotsLocked(rm)

	case "roll":
		if !rm.Started || rm.Finished || rm.Turn != seat || rm.PendingAction != "" {
			return nil, fmt.Errorf("%w: 当前不能掷骰子", ErrEcoBadInput)
		}
		executeMonopolyStepLocked(rm, seat)
		s.advanceMonopolyBotsLocked(rm)

	case "buy":
		if !rm.Started || rm.Finished || rm.Turn != seat || rm.PendingAction != "buy" {
			return nil, fmt.Errorf("%w: 当前无待购买地产", ErrEcoBadInput)
		}
		p := rm.Players[seat]
		tile := rm.Tiles[p.Position]
		if p.Cash < tile.Price {
			return nil, fmt.Errorf("%w: 现金不足", ErrEcoBadInput)
		}
		p.Cash -= tile.Price
		tile.OwnerSeat = seat
		rm.PendingAction = ""
		syncMonopolyRoomDerivedFieldsLocked(rm)
		rm.LastMoveLog = fmt.Sprintf("🏠 %s 成功购入【%s】（剩余 %d 金币）", p.DisplayName, tile.Name, p.Cash)
		advanceMonopolyTurnLocked(rm)
		s.advanceMonopolyBotsLocked(rm)

	case "upgrade":
		if !rm.Started || rm.Finished || rm.Turn != seat || rm.PendingAction != "upgrade" {
			return nil, fmt.Errorf("%w: 当前无待升级地产", ErrEcoBadInput)
		}
		p := rm.Players[seat]
		tile := rm.Tiles[p.Position]
		if p.Cash < 100 || tile.Level >= 3 {
			return nil, fmt.Errorf("%w: 无法升级地产", ErrEcoBadInput)
		}
		p.Cash -= 100
		tile.Level++
		tile.CurrentRent = CalcMonopolyTileRent(tile)
		rm.PendingAction = ""
		syncMonopolyRoomDerivedFieldsLocked(rm)
		rm.LastMoveLog = fmt.Sprintf("🏗 %s 将【%s】升级至 Lv.%d（过路费 %d 金币）", p.DisplayName, tile.Name, tile.Level, tile.CurrentRent)
		advanceMonopolyTurnLocked(rm)
		s.advanceMonopolyBotsLocked(rm)

	case "pass", "skip":
		if !rm.Started || rm.Finished || rm.Turn != seat || rm.PendingAction == "" {
			return nil, fmt.Errorf("%w: 当前无需跳过", ErrEcoBadInput)
		}
		rm.PendingAction = ""
		advanceMonopolyTurnLocked(rm)
		s.advanceMonopolyBotsLocked(rm)

	case "settle":
		if !rm.Started {
			return nil, fmt.Errorf("%w: 大富翁对局尚未开始，无法结算", ErrEcoBadInput)
		}
		if rm.Finished || rm.Settled {
			return nil, fmt.Errorf("%w: 本局已完成结算，禁止重复结算刷榜", ErrEcoBadInput)
		}
		if humanCount > 1 && rm.HostUserID != "" && rm.HostUserID != uid && !actor.IsAdmin {
			return nil, fmt.Errorf("%w: 多人对局仅房主或管理员可执行提前结算", ErrEcoForbidden)
		}
		syncMonopolyRoomDerivedFieldsLocked(rm)
		best := rm.Players[0]
		for _, p := range rm.Players[1:] {
			if p.NetWorth > best.NetWorth {
				best = p
			}
		}
		rm.Finished = true
		rm.Status = "finished"
		rm.PendingAction = ""
		rm.WinnerUserID = best.UserID
		rm.WinnerName = best.DisplayName
		rm.LastMoveLog = fmt.Sprintf("🏆 提前核算结算：%s 以总资产 %d 金币夺冠！", best.DisplayName, best.NetWorth)

	default:
		return nil, fmt.Errorf("%w: 未知大富翁操作 %s", ErrEcoBadInput, action)
	}

	syncMonopolyRoomDerivedFieldsLocked(rm)
	if rm.Finished && !rm.Settled {
		s.recordMonopolyWinnerScoreLocked(rm)
	}

	rm.Revision++
	rm.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return cloneEco(rm), nil
}
