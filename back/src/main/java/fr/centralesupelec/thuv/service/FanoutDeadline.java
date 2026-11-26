package fr.centralesupelec.thuv.service;

import java.time.Duration;

/** Checks the time one cluster gets to answer a call made to every cluster. */
final class FanoutDeadline {
    private FanoutDeadline() {
    }

    // A zero, negative or sub-millisecond value would make every call fail at once, with only
    // warnings in the log: refuse it at startup instead.
    static Duration requirePositive(Duration deadline) {
        if (deadline == null || deadline.toMillis() <= 0) {
            throw new IllegalArgumentException(
                    "go.app.fanout-deadline must be at least 1ms, got " + deadline);
        }
        return deadline;
    }
}
