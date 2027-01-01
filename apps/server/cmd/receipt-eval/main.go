// receipt-eval은 폴더의 영수증을 인식하고 정답과 비교해 지표를 출력한다.
//
// 운영과 같은 receipt.parse 작업을 메모리 저장소로 실행한다. 사진은 그 작업이 다시 인코딩하므로 EXIF의 위치가 전송되지 않는다.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/ai"
	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
)

const maxKeyBytes = 4096

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type options struct {
	dir, model, dataset, out, promptDir string
	limit                               int
	keyStdin                            bool
}

func parseOptions(args []string, getenv func(string) string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("receipt-eval", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.dir, "dir", filepath.Join(getenv("W"), "receipt-eval"), "영수증과 manifest.json이 있는 폴더")
	flags.StringVar(&opts.model, "model", ai.DefaultLiteLLMModel, "LiteLLM 모델 이름")
	flags.IntVar(&opts.limit, "limit", 0, "앞에서부터 평가할 표본 수. 0이면 전체")
	flags.StringVar(&opts.dataset, "dataset", "", "jawildtext, korie, custom 가운데 하나. 비우면 전체")
	flags.StringVar(&opts.out, "out", "", "JSON 결과를 저장할 경로")
	flags.StringVar(&opts.promptDir, "prompt-dir", "internal/application/receipts/prompt", "prompt.txt와 schema.json이 있는 폴더")
	flags.BoolVar(&opts.keyStdin, "api-key-stdin", false, "LiteLLM 키를 표준 입력에서 읽음. 기본은 JOURNEY_LITELLM_API_KEY")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	switch {
	case flags.NArg() > 0:
		return options{}, errors.New("알 수 없는 인수가 있습니다")
	case opts.limit < 0:
		return options{}, errors.New("-limit은 0 이상이어야 합니다")
	case opts.dataset != "" && opts.dataset != datasetJa && opts.dataset != datasetKo && opts.dataset != datasetCustom:
		return options{}, errors.New("-dataset은 jawildtext, korie, custom 가운데 하나여야 합니다")
	case opts.out != "" && inside(opts.dir, opts.out):
		return options{}, errors.New("-out은 -dir 밖의 경로여야 합니다")
	}
	return opts, nil
}

func inside(dir, path string) bool {
	dir, dirErr := filepath.Abs(dir)
	path, pathErr := filepath.Abs(path)
	if dirErr != nil || pathErr != nil {
		return true
	}
	relative, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(relative)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	opts, err := parseOptions(args, getenv, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(opts.dir)
	if err != nil {
		return fmt.Errorf("평가 폴더: %w", err)
	}
	defer func() { _ = root.Close() }()
	samples, err := loadSamples(root, opts.dataset, opts.limit)
	if err != nil {
		return err
	}
	adapter, err := newAdapter(opts, getenv, stdin)
	if err != nil {
		return err
	}

	eval := evaluator{root: root, recognizer: recognizer{adapter}, retryDelay: 2 * time.Second}
	scores, runErr := eval.all(ctx, samples, stderr)
	report := newReport(opts.model, len(samples), scores)
	if err := report.write(stdout); err != nil {
		return err
	}
	if opts.out != "" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(opts.out, append(data, '\n'), 0o600); err != nil {
			return fmt.Errorf("JSON 결과 저장: %w", err)
		}
	}
	return runErr
}

func newAdapter(opts options, getenv func(string) string, stdin io.Reader) (*ai.ReceiptAdapter, error) {
	prompt, err := os.ReadFile(filepath.Join(opts.promptDir, "prompt.txt"))
	if err != nil {
		return nil, fmt.Errorf("지시문: %w", err)
	}
	schema, err := os.ReadFile(filepath.Join(opts.promptDir, "schema.json"))
	if err != nil {
		return nil, fmt.Errorf("응답 스키마: %w", err)
	}
	key := getenv("JOURNEY_LITELLM_API_KEY")
	if opts.keyStdin {
		data, err := io.ReadAll(io.LimitReader(stdin, maxKeyBytes))
		if err != nil {
			return nil, errors.New("표준 입력에서 LiteLLM 키를 읽지 못했습니다")
		}
		key = string(data)
	}
	key = strings.TrimSpace(key)
	if strings.HasPrefix(key, "vault:") {
		return nil, errors.New("JOURNEY_LITELLM_API_KEY가 해석하지 않은 Vault 참조입니다")
	}
	adapter, err := ai.NewReceiptAdapter(ai.ReceiptConfig{HTTP: shared.HTTP{BaseURL: getenv("JOURNEY_LITELLM_BASE_URL")}, APIKey: key,
		PrimaryModel: opts.model, Prompt: string(prompt), Schema: schema})
	if errors.Is(err, ai.ErrNotConfigured) {
		return nil, errors.New("JOURNEY_LITELLM_BASE_URL과 LiteLLM 키가 필요합니다")
	}
	return adapter, err
}
