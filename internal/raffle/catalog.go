package raffle

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
)

//go:embed manifest.json
var manifestJSON []byte

func RawManifestJSON() []byte { return manifestJSON }

type Prize struct {
	Key                string `json:"key"`
	Name               string `json:"name"`
	ResourceCode       string `json:"resourceCode,omitempty"`
	Model              string `json:"model,omitempty"`
	NativeCollectionID int    `json:"nativeCollectionId,omitempty"`
}

type Tier struct {
	Rank           int     `json:"rank"`
	Label          string  `json:"label"`
	MaxRoll        int     `json:"maxRoll"`
	HolidayMaxRoll int     `json:"holidayMaxRoll"`
	Category       string  `json:"category"`
	PlayerChoice   bool    `json:"playerChoice"`
	Prizes         []Prize `json:"prizes"`
}

type Store struct {
	ID                      string `json:"id"`
	WorldID                 string `json:"worldId"`
	Name                    string `json:"name"`
	AcceptsWinningCan       bool   `json:"acceptsWinningCan"`
	QualifyingItemPricesYen []int  `json:"qualifyingItemPricesYen"`
	HasHolidayOdds          bool   `json:"hasHolidayOdds"`
	Tiers                   []Tier `json:"tiers"`
}

type Manifest struct {
	Schema            string  `json:"schema"`
	SourceGame        string  `json:"sourceGame"`
	RollBound         int     `json:"rollBound"`
	Stores            []Store `json:"stores"`
	CommonFifthPrizes []Prize `json:"commonFifthPrizes"`
}

type TierOdds struct {
	Rank        int
	Label       string
	Weight      int
	Denominator int
	Probability float64
}

type DrawOptions struct {
	Holiday       bool
	PreferredKey  string
	UseWinningCan bool
}

type DrawResult struct {
	StoreID        string  `json:"storeId"`
	WorldID        string  `json:"worldId"`
	Roll           int     `json:"roll"`
	Holiday        bool    `json:"holiday"`
	UsedWinningCan bool    `json:"usedWinningCan"`
	Rank           int     `json:"rank"`
	Label          string  `json:"label"`
	Category       string  `json:"category"`
	Won            bool    `json:"won"`
	PlayerChoice   bool    `json:"playerChoice"`
	Prize          *Prize  `json:"prize,omitempty"`
	Choices        []Prize `json:"choices,omitempty"`
}

type Catalog struct {
	manifest     Manifest
	storesByID   map[string]Store
	storesByArea map[string]Store
}

func Load() (*Catalog, error) {
	var m Manifest
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		return nil, fmt.Errorf("decode raffle manifest: %w", err)
	}
	if m.Schema != "new-yokosuka-raffle-manifest-v1" {
		return nil, fmt.Errorf("unsupported raffle schema %q", m.Schema)
	}
	if m.RollBound != 1000 {
		return nil, fmt.Errorf("unexpected raffle roll bound %d", m.RollBound)
	}
	if len(m.Stores) == 0 || len(m.CommonFifthPrizes) == 0 {
		return nil, errors.New("empty raffle catalog")
	}
	byID := make(map[string]Store, len(m.Stores))
	byArea := make(map[string]Store, len(m.Stores))
	for _, s := range m.Stores {
		if s.ID == "" || s.WorldID == "" || len(s.Tiers) == 0 {
			return nil, fmt.Errorf("invalid raffle store %q", s.ID)
		}
		prevNormal := -1
		prevHoliday := -1
		for _, tier := range s.Tiers {
			if tier.MaxRoll <= prevNormal || tier.MaxRoll >= m.RollBound {
				return nil, fmt.Errorf("invalid normal threshold in store %q rank %d", s.ID, tier.Rank)
			}
			if tier.HolidayMaxRoll <= prevHoliday || tier.HolidayMaxRoll >= m.RollBound {
				return nil, fmt.Errorf("invalid holiday threshold in store %q rank %d", s.ID, tier.Rank)
			}
			prevNormal = tier.MaxRoll
			prevHoliday = tier.HolidayMaxRoll
		}
		if prevNormal != m.RollBound-1 || prevHoliday != m.RollBound-1 {
			return nil, fmt.Errorf("incomplete raffle distribution in store %q", s.ID)
		}
		byID[s.ID] = s
		byArea[s.WorldID] = s
	}
	return &Catalog{
		manifest:     m,
		storesByID:   byID,
		storesByArea: byArea,
	}, nil
}

func MustLoad() *Catalog {
	c, err := Load()
	if err != nil {
		panic(err)
	}
	return c
}

func (c *Catalog) Manifest() Manifest {
	return c.manifest
}

func (c *Catalog) Store(idOrWorld string) (Store, bool) {
	if s, ok := c.storesByID[idOrWorld]; ok {
		return s, true
	}
	s, ok := c.storesByArea[idOrWorld]
	return s, ok
}

func (c *Catalog) TierProbabilities(storeID string, holiday bool) ([]TierOdds, error) {
	store, ok := c.Store(storeID)
	if !ok {
		return nil, fmt.Errorf("unknown raffle store %q", storeID)
	}
	useHoliday := holiday && store.HasHolidayOdds
	odds := make([]TierOdds, 0, len(store.Tiers))
	prev := -1
	for _, tier := range store.Tiers {
		maxRoll := tier.MaxRoll
		if useHoliday {
			maxRoll = tier.HolidayMaxRoll
		}
		weight := maxRoll - prev
		prev = maxRoll
		odds = append(odds, TierOdds{
			Rank:        tier.Rank,
			Label:       tier.Label,
			Weight:      weight,
			Denominator: c.manifest.RollBound,
			Probability: float64(weight) / float64(c.manifest.RollBound),
		})
	}
	return odds, nil
}

// Draw executes the exact Shenmue Dreamcast MAPINFO.BIN raffle draw for the
// given store using a server-supplied bounded integer draw function in [0, n).
func (c *Catalog) Draw(
	storeID string,
	opts DrawOptions,
	draw func(int) (int, error),
) (DrawResult, error) {
	store, ok := c.Store(storeID)
	if !ok {
		return DrawResult{}, fmt.Errorf("unknown raffle store %q", storeID)
	}
	if draw == nil {
		return DrawResult{}, errors.New("missing raffle draw source")
	}
	roll, err := draw(c.manifest.RollBound)
	if err != nil {
		return DrawResult{}, err
	}
	if roll < 0 || roll >= c.manifest.RollBound {
		return DrawResult{}, fmt.Errorf("invalid raffle roll %d", roll)
	}

	useHoliday := opts.Holiday && store.HasHolidayOdds
	var matched Tier
	found := false
	for _, tier := range store.Tiers {
		limit := tier.MaxRoll
		if useHoliday {
			limit = tier.HolidayMaxRoll
		}
		if roll <= limit {
			matched = tier
			found = true
			break
		}
	}
	if !found {
		return DrawResult{}, fmt.Errorf("unmatched raffle roll %d", roll)
	}

	res := DrawResult{
		StoreID:        store.ID,
		WorldID:        store.WorldID,
		Roll:           roll,
		Holiday:        useHoliday,
		UsedWinningCan: opts.UseWinningCan,
		Rank:           matched.Rank,
		Label:          matched.Label,
		Category:       matched.Category,
		Won:            matched.Category != "none",
		PlayerChoice:   matched.PlayerChoice,
	}

	switch matched.Category {
	case "none":
		return res, nil
	case "common_capsule":
		idx, err := draw(len(c.manifest.CommonFifthPrizes))
		if err != nil {
			return DrawResult{}, err
		}
		if idx < 0 || idx >= len(c.manifest.CommonFifthPrizes) {
			return DrawResult{}, fmt.Errorf("invalid common prize index %d", idx)
		}
		p := c.manifest.CommonFifthPrizes[idx]
		res.Prize = &p
		return res, nil
	default:
		if len(matched.Prizes) == 0 {
			return DrawResult{}, fmt.Errorf("empty prize pool for store %q rank %d", store.ID, matched.Rank)
		}
		if matched.PlayerChoice {
			res.Choices = append([]Prize(nil), matched.Prizes...)
			if opts.PreferredKey != "" {
				for _, candidate := range matched.Prizes {
					if candidate.Key == opts.PreferredKey {
						p := candidate
						res.Prize = &p
						return res, nil
					}
				}
			}
			p := matched.Prizes[0]
			res.Prize = &p
			return res, nil
		}
		p := matched.Prizes[0]
		res.Prize = &p
		return res, nil
	}
}
