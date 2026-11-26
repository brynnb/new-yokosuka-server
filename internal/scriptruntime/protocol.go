package scriptruntime

import "github.com/brynnb/new-yokosuka-server/internal/scriptcontent"

const ProtocolVersion = "new-yokosuka-yarn-runtime-v1"

type Value struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type Variable struct {
	Name  string `json:"name"`
	Value Value  `json:"value"`
}

type StartRequest struct {
	Program   []byte
	StartNode string
	Variables []Variable
}

type startMessage struct {
	ProtocolVersion string               `json:"protocolVersion"`
	ProgramBase64   string               `json:"programBase64"`
	StartNode       string               `json:"startNode"`
	Functions       []functionDefinition `json:"functions"`
	Variables       []Variable           `json:"variables"`
}

type functionDefinition struct {
	Name           string   `json:"name"`
	ReturnType     string   `json:"returnType"`
	ParameterTypes []string `json:"parameterTypes"`
}

// ParkInputSample is an input-mask transition at a frame of one EVSN lead-in.
type ParkInputSample struct {
	Frame int    `json:"frame"`
	Mask  uint16 `json:"mask"`
}

type Input struct {
	ParkInputs       []ParkInputSample `json:"parkInputs,omitempty"`
	Type             string            `json:"type"`
	QueryID          *int              `json:"queryId,omitempty"`
	OptionID         *int              `json:"optionId,omitempty"`
	Value            *Value            `json:"value,omitempty"`
	ChallengeToken   string            `json:"challengeToken,omitempty"`
	ChallengeOutcome string            `json:"challengeOutcome,omitempty"`
	CombatToken      string            `json:"combatToken,omitempty"`
	Combat           *CombatResult     `json:"combat,omitempty"`
	Navigation       *NavigationIntent `json:"navigation,omitempty"`
	Driving          *DrivingIntent    `json:"driving,omitempty"`
}

type DrivingIntent struct {
	Sequence int64   `json:"sequence"`
	Throttle float64 `json:"throttle"`
	Brake    float64 `json:"brake"`
	Steering float64 `json:"steering"`
}

type NavigationIntent struct {
	Sequence int64   `json:"sequence"`
	MoveX    float64 `json:"moveX"`
	MoveZ    float64 `json:"moveZ"`
	Hide     bool    `json:"hide"`
	Sprint   bool    `json:"sprint"`
	Use      bool    `json:"use"`
}

type CombatResult struct {
	Outcome string `json:"outcome"`
}

type Event struct {
	Type          string                           `json:"type"`
	Sequence      int                              `json:"sequence"`
	QueryID       *int                             `json:"queryId,omitempty"`
	Name          string                           `json:"name,omitempty"`
	Node          string                           `json:"node,omitempty"`
	LineID        string                           `json:"lineId,omitempty"`
	Substitutions []string                         `json:"substitutions,omitempty"`
	Arguments     []scriptcontent.CompiledArgument `json:"arguments,omitempty"`
	Options       []Option                         `json:"options,omitempty"`
	Message       string                           `json:"message,omitempty"`
}

type Option struct {
	ID            int      `json:"id"`
	LineID        string   `json:"lineId"`
	Substitutions []string `json:"substitutions"`
	IsAvailable   bool     `json:"isAvailable"`
}

func Continue() Input { return Input{Type: "continue"} }

func Cancel() Input { return Input{Type: "cancel"} }

func Select(optionID int) Input { return Input{Type: "select", OptionID: &optionID} }

func QueryResult(queryID int, value Value) Input {
	return Input{Type: "queryResult", QueryID: &queryID, Value: &value}
}
