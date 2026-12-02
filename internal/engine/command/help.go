package command

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xc0de1ab/muhan/internal/commandspec"
	"github.com/0xc0de1ab/muhan/internal/persist/legacykr"
	"github.com/0xc0de1ab/muhan/internal/textfmt"
)

var ErrHelpRootRequired = errors.New("help root required")

type helpTopic struct {
	Name   string
	Number int
}

type helpIndex struct {
	root     string
	registry commandspec.Registry
}

func NewHelpHandler(root string, registry commandspec.Registry) Handler {
	index := &helpIndex{root: root, registry: registry}
	return func(ctx *Context, resolved ResolvedCommand) (Status, error) {
		if index.root == "" {
			return StatusDefault, ErrHelpRootRequired
		}

		file := "helpfile"
		if topic := helpTopicArg(resolved); topic != "" {
			switch topic {
			case "주술":
				file = "spellfile"
			case "정책":
				file = "policy"
			default:
				if match, ok := index.registry.Resolve(topic); ok {
					file = fmt.Sprintf("help.%d", match.Command.Number)
				} else if spell, ok := index.resolveSpell(topic); ok {
					file = fmt.Sprintf("spell.%d", spell.Number)
				} else {
					ctx.WriteString("그 명령어에 대한 도움말은 없습니다.\n")
					return StatusDefault, nil
				}
			}
		}

		text, err := index.read(file)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				ctx.WriteString("화일을 읽을 수 없습니다.\n")
				return StatusDoPrompt, nil
			}
			return StatusDefault, err
		}
		return renderLegacyViewFile(ctx, text, "도움말 읽기 상태를 시작할 수 없습니다")
	}
}

func NewWelcomeHandler(root string) Handler {
	index := &helpIndex{root: root}
	return func(ctx *Context, _ ResolvedCommand) (Status, error) {
		if index.root == "" {
			return StatusDefault, ErrHelpRootRequired
		}
		text, err := index.read("welcome")
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				ctx.WriteString("화일을 읽을 수 없습니다.\n")
				return StatusDoPrompt, nil
			}
			return StatusDefault, err
		}
		return renderLegacyViewFile(ctx, text, "환영말 읽기 상태를 시작할 수 없습니다")
	}
}

func helpTopicArg(resolved ResolvedCommand) string {
	if len(resolved.Args) == 0 {
		return ""
	}
	return strings.TrimSpace(resolved.Args[0])
}

func (i *helpIndex) read(name string) (string, error) {
	path := filepath.Join(i.root, "help", filepath.Clean(name))
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text, err := legacykr.ValidUTF8OrDecodeContext(legacykr.Context{
		Path:  path,
		Field: "help text",
	}, data)
	if err != nil {
		return "", err
	}
	text = textfmt.RenderLegacyColors(text, textfmt.Options{})
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text, nil
}

func (i *helpIndex) resolveSpell(topic string) (helpTopic, bool) {
	for _, s := range studySpells {
		if s.name == "" || s.power <= 0 {
			continue
		}
		if s.name == topic || strings.HasPrefix(s.name, topic) {
			return helpTopic{Name: s.name, Number: s.power - 1}, true
		}
	}
	return helpTopic{}, false
}

func readLegacyTextFile(path, field string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return legacykr.ValidUTF8OrDecodeContext(legacykr.Context{Path: path, Field: field}, data)
}
