package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// errNoProcessor guards against a Loop built without a Processor.
var errNoProcessor = errors.New("worker: loop has no processor")

// Reader is what the loop needs from a Kafka consumer-group reader.
type Reader interface {
	// FetchMessage blocks until a message arrives or ctx is done.
	// It does not commit anything.
	FetchMessage(ctx context.Context) (Message, error)
	// CommitMessage commits msg's offset for the consumer group. Kafka
	// stores one offset per partition, so this also covers earlier messages
	// of the same partition.
	CommitMessage(ctx context.Context, msg Message) error
}

// Loop fetches messages one by one, handles each, and commits it only
// after the Processor says it is finished.
type Loop struct {
	reader        Reader
	processor     *Processor
	logger        *slog.Logger
	commitTimeout time.Duration
	backoffMin    time.Duration
	backoffMax    time.Duration
}

// NewLoop creates a Loop. commitTimeout limits one commit. Retries wait
// backoffMin at first, doubling up to backoffMax.
func NewLoop(reader Reader, processor *Processor, logger *slog.Logger, commitTimeout, backoffMin, backoffMax time.Duration) *Loop {
	return &Loop{
		reader:        reader,
		processor:     processor,
		logger:        logger,
		commitTimeout: commitTimeout,
		backoffMin:    backoffMin,
		backoffMax:    backoffMax,
	}
}

// Run works until ctx is cancelled (shutdown), then returns nil.
func (l *Loop) Run(ctx context.Context) error {
	if l.processor == nil {
		return errNoProcessor
	}
	fetchBackoff := l.backoffMin
	for {
		msg, err := l.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil // shutting down
			}
			l.logger.Warn("fetch message failed, retrying", "error", err, "wait", fetchBackoff.String())
			if !sleep(ctx, fetchBackoff) {
				return nil
			}
			fetchBackoff = min(2*fetchBackoff, l.backoffMax)
			continue
		}
		fetchBackoff = l.backoffMin

		if !l.handleUntilFinished(ctx, msg) {
			// Shutdown while the message kept failing: do not commit.
			// After a restart the group gets this message again.
			return nil
		}
		l.commit(ctx, msg)
	}
}

// handleUntilFinished calls the Processor until the message is finished.
// It must not move on to the next message while this one needs a retry:
// committing a later offset would also commit this one, and its order
// would stay pending forever. It returns false if ctx ends first.
func (l *Loop) handleUntilFinished(ctx context.Context, msg Message) bool {
	wait := l.backoffMin
	for {
		// WithoutCancel: a message that has started is allowed to finish
		// during shutdown. MongoDB and Redis calls still have their own timeouts.
		outcome, err := l.processor.Handle(context.WithoutCancel(ctx), msg)
		if outcome.ShouldCommit() {
			return true
		}
		l.logger.Warn("handle message failed, retrying the same message",
			"partition", msg.Partition, "offset", msg.Offset, "error", err, "wait", wait.String())
		if !sleep(ctx, wait) {
			return false
		}
		wait = min(2*wait, l.backoffMax)
	}
}

// commit saves the offset. A failure is only logged (decision D4-A): the
// message was handled, and if Kafka sends it again, MarkProcessed changes
// nothing the second time.
func (l *Loop) commit(ctx context.Context, msg Message) {
	// The work is done, so commit even if shutdown has just started.
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.commitTimeout)
	defer cancel()
	if err := l.reader.CommitMessage(commitCtx, msg); err != nil {
		l.logger.Error("commit offset failed, message may be delivered again",
			"partition", msg.Partition, "offset", msg.Offset, "error", err)
	}
}

// sleep waits for d or until ctx is done. It returns false if ctx ended.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
