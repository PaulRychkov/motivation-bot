package foodbench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
)

const replayImage = "replay"

var ErrNoReplies = errors.New("нет сохранённых ответов модели")

type Runner struct {
	Pipe   *foodphoto.Pipeline
	Rows   Store
	Raw    RawStore
	Out    io.Writer
	Replay bool
}

func (r *Runner) Run(ctx context.Context, dishes []Dish) ([]Row, error) {
	known := map[string]Row{}
	if !r.Replay {
		var err error
		if known, err = r.Rows.Load(); err != nil {
			return nil, fmt.Errorf("прежние результаты: %w", err)
		}
	}
	rows := make([]Row, 0, len(dishes))
	for _, dish := range dishes {
		if err := ctx.Err(); err != nil {
			return rows, err
		}
		if old, ok := known[dish.ID]; ok && old.Done() {
			fmt.Fprintf(r.Out, "\n%s: уже есть в результатах, пропуск\n", dish.ID)
			rows = append(rows, old)
			continue
		}
		row, err := r.dish(ctx, dish)
		if err != nil {
			return rows, err
		}
		if !r.Replay {
			if err := r.Rows.Append(row); err != nil {
				return rows, fmt.Errorf("запись результата %s: %w", dish.ID, err)
			}
		}
		PrintDish(r.Out, dish, row)
		rows = append(rows, row)
	}
	return rows, nil
}

func (r *Runner) dish(ctx context.Context, dish Dish) (Row, error) {
	row := Row{Dish: dish.ID, Truth: dish.Truth, At: time.Now().UTC()}
	pipe, image, err := r.source(dish)
	if err != nil {
		row.Error = err.Error()
		return row, nil
	}
	out, err := pipe.Analyze(ctx, foodphoto.Input{Images: []string{image}, Priority: foodphoto.Bench})
	row.Requests, row.Cached = out.Requests, out.Cached
	if !r.Replay {
		if saveErr := r.Raw.Save(dish.ID, out.Replies); saveErr != nil {
			row.Notes = append(row.Notes, "ответы модели не сохранены: "+saveErr.Error())
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return row, ctx.Err()
		}
		row.Error = err.Error()
		return row, nil
	}
	row.Notes = append(row.Notes, out.Problems...)
	row.Notes = append(row.Notes, out.Result.Notes...)
	if !out.Result.Food {
		row.Error = "модель сочла снимок не едой: " + out.Result.Text
		return row, nil
	}
	row.Arms = map[string]Measures{}
	for _, arm := range Arms {
		lines, ok := armLines(out.Result, arm)
		if !ok {
			continue
		}
		estimated := pipe.Estimate(ctx, lines)
		if len(estimated.SearchErrors) > 0 {
			row.Notes = append(row.Notes, "поиск по таблице не удался: "+estimated.SearchErrors[0].Error())
		}
		row.Arms[arm] = measure(estimated.Items)
		if arm == ArmFused {
			row.Items = len(estimated.Items)
		}
	}
	if len(row.Arms) == 0 {
		row.Error = "ни одного предмета с весом"
	}
	return row, nil
}

func (r *Runner) source(dish Dish) (*foodphoto.Pipeline, string, error) {
	if r.Replay {
		replies, err := r.Raw.Load(dish.ID)
		if err != nil {
			return nil, "", err
		}
		if len(replies) == 0 {
			return nil, "", ErrNoReplies
		}
		next := 0
		replay := *r.Pipe
		replay.Pace, replay.Cache = nil, nil
		replay.Ask = func(context.Context, openrouter.ChatRequest) (openrouter.Message, error) {
			if next >= len(replies) {
				return openrouter.Message{}, ErrNoReplies
			}
			next++
			return openrouter.Message{Role: "assistant", Content: replies[next-1]}, nil
		}
		return &replay, replayImage, nil
	}
	if dish.Image == "" {
		return nil, "", errors.New("нет снимка")
	}
	image, err := ImageData(dish.Image)
	if err != nil {
		return nil, "", err
	}
	return r.Pipe, image, nil
}
