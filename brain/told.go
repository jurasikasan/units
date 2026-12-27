package brain

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A recognition with no words — keys pressed, a tone, a silence, a level, a
// sound, how the line was — is told in a line from its input_type and the
// scalar fields of its data the sense documents (CONTRACT §2.3). What the
// sense means by them stays the sense's: the brain renders, it does not
// interpret. Arrays and objects (a tone's cadence, a voice's embedding)
// never reach the model.

// wordTypes are the input types whose substance is words (text, read) or a
// picture: a recognition of one with none of them is empty, as ever.
var wordTypes = map[string]bool{
	"speech": true,                                                   // hearing
	"video":  true, "frame": true, "description": true, "read": true, // sight
}

// notTold are the fields of data every recognition has or that the brain
// reads already: never part of a wordless line.
var notTold = map[string]bool{
	"request_id": true, "source": true, "completion_cause": true, "input_type": true,
	"started_at": true, "ended_at": true, "text": true, "read": true, "frame": true,
	"frame_error": true, "language": true, "clock": true, "urgency": true, "is_state": true,
	"visit": true,
}

// Told is what a recognition with no words tells, after `<input_type>: `,
// or "" when it tells nothing (a word type, a voice's embedding, no input
// type, no scalar field).
func Told(inputType string, data map[string]any, started, ended time.Time) string {
	if inputType == "" || wordTypes[inputType] {
		return ""
	}
	str := func(k string) string { s, _ := data[k].(string); return strings.TrimSpace(s) }
	num := func(k string) (float64, bool) { f, ok := data[k].(float64); return f, ok }
	var what []string
	switch inputType {
	case "voice":
		// An embedding, and nothing to say in words (UNIT-219): empty.
		return ""
	case "dtmf":
		if d := str("digits"); d != "" {
			what = append(what, d)
		}
	case "tones":
		if t := str("tone"); t != "" {
			what = append(what, t)
		}
		if c, ok := num("cycles"); ok {
			unit := " cycles"
			if c == 1 {
				unit = " cycle"
			}
			what = append(what, number(c)+unit)
		}
	case "level":
		switch finding := str("finding"); finding {
		case "silence":
			s := "silence"
			if d := ended.Sub(started); d > 0 {
				s += ", " + strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + "s"
			}
			what = append(what, s)
		default:
			s := ""
			if l, ok := num("level_dbfs"); ok {
				s = tenths(l) + " dBFS"
			}
			if p, ok := num("peak_dbfs"); ok {
				s = strings.TrimSpace(s + " (peak " + tenths(p) + ")")
			}
			if finding != "" && finding != "level" {
				s = strings.TrimSpace(finding + " " + s)
			}
			if s != "" {
				what = append(what, s)
			}
		}
	case "sound":
		s := str("sound")
		if sc, ok := num("score"); ok {
			s = strings.TrimSpace(s + " " + strconv.FormatFloat(sc, 'f', 2, 64))
		}
		if s != "" {
			what = append(what, s)
		}
	case "quality":
		if lost, ok := num("lost"); ok {
			s := "lost " + number(lost)
			if exp, ok := num("expected"); ok {
				s += "/" + number(exp)
			}
			what = append(what, s)
		}
		if j, ok := num("jitter_ms"); ok {
			what = append(what, "jitter "+number(math.Round(j))+" ms")
		}
		for _, k := range []string{"late", "reordered", "duplicated"} {
			if n, ok := num(k); ok && n > 0 {
				what = append(what, k+" "+number(n))
			}
		}
		if f, _ := data["final"].(bool); f {
			what = append(what, "final")
		}
	default:
		return scalars(inputType, data)
	}
	if len(what) == 0 {
		return ""
	}
	return inputType + ": " + strings.Join(what, ", ")
}

// scalars tells a recognition of an input type the brain has no renderer
// for: its scalar fields, key=value, sorted by key.
func scalars(inputType string, data map[string]any) string {
	var kv []string
	for k, v := range data {
		if notTold[k] {
			continue
		}
		var s string
		switch v := v.(type) {
		case string:
			if s = strings.TrimSpace(v); s == "" {
				continue
			}
		case float64:
			s = number(v)
		case bool:
			s = strconv.FormatBool(v)
		default: // arrays, objects, null: never rendered
			continue
		}
		kv = append(kv, k+"="+s)
	}
	if len(kv) == 0 {
		return ""
	}
	sort.Strings(kv)
	return inputType + ": " + strings.Join(kv, ", ")
}

// number is a JSON number as written: 3, 0.5.
func number(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// tenths is a level to a tenth of a dB, no trailing .0: -38, -37.5.
func tenths(f float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(math.Round(f*10)/10, 'f', 1, 64), ".0")
}

// toldOf reads data whole for Told.
func toldOf(raw string, inputType string, started, ended time.Time) string {
	if inputType == "" || wordTypes[inputType] {
		return ""
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return ""
	}
	return Told(inputType, data, started, ended)
}
