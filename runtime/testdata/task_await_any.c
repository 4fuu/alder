/* Two-child await.any: the fast child wins the first call after registration,
 * its result is read through the most-recent-await accessors, and the
 * cancelled loser can still be awaited normally. */
#include "alder.h"

#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

static int failures = 0;
#define CHECK(cond)                                                        \
    do {                                                                   \
        if (!(cond)) {                                                     \
            fprintf(stderr, "FAIL %s:%d: %s\n", __FILE__, __LINE__, #cond); \
            failures += 1;                                                 \
        }                                                                  \
    } while (0)

typedef struct {
    uint64_t value;
} ChildFrame;

typedef struct {
    uint32_t state;
} ParentFrame;

static uint64_t fast_id;
static uint64_t slow_id;
static uint64_t winner_value;
static int winner_first;
static int loser_cancelled;
static int parent_done;

static AlderStepStatus fast_step(AlderTask *task, AlderDomain *results,
                                 void *frame_ptr, AlderDomain *frame_domain) {
    (void)task;
    (void)results;
    (void)frame_domain;
    ((ChildFrame *)frame_ptr)->value = UINT64_C(7);
    return ALDER_STEP_DONE;
}

static AlderStepStatus slow_step(AlderTask *task, AlderDomain *results,
                                 void *frame_ptr, AlderDomain *frame_domain) {
    (void)task;
    (void)results;
    (void)frame_ptr;
    (void)frame_domain;
    if (alder_task_cancelled()) {
        return ALDER_STEP_CANCELLED;
    }
    if (!alder_timer_in(UINT64_C(1000))) {
        return ALDER_STEP_DONE;
    }
    return ALDER_STEP_PARK;
}

static AlderStepStatus winner_taken(ParentFrame *frame) {
    winner_first = 1;
    winner_value = *(const uint64_t *)alder_task_await_result_slice(0).data;
    alder_task_release_awaited();
    alder_task_cancel(slow_id);
    if (!alder_task_await(slow_id)) {
        frame->state = 2;
        return ALDER_STEP_PARK;
    }
    loser_cancelled = alder_task_awaited_cancelled() ? 1 : 0;
    alder_task_release_awaited();
    parent_done = 1;
    return ALDER_STEP_DONE;
}

static AlderStepStatus parent_step(AlderTask *task, AlderDomain *results,
                                   void *frame_ptr, AlderDomain *frame_domain) {
    (void)task;
    (void)results;
    (void)frame_domain;
    ParentFrame *frame = (ParentFrame *)frame_ptr;
    if (frame->state == 0) {
        if (!alder_task_await_any(fast_id, slow_id)) {
            frame->state = 1;
            return ALDER_STEP_PARK;
        }
        return winner_taken(frame);
    }
    if (frame->state == 1) {
        if (!alder_task_await_any(fast_id, slow_id)) {
            return ALDER_STEP_DONE;
        }
        return winner_taken(frame);
    }
    /* The single await registered in winner_taken; the resumed step reads
     * the completed loser directly. */
    loser_cancelled = alder_task_awaited_cancelled() ? 1 : 0;
    alder_task_release_awaited();
    parent_done = 1;
    return ALDER_STEP_DONE;
}

int main(void) {
    AlderDomain domain;
    CHECK(alder_domain_init(&domain, NULL));
    ParentFrame *parent_frame = (ParentFrame *)alder_domain_alloc(
        &domain, sizeof(ParentFrame), _Alignof(ParentFrame));
    ChildFrame *fast_frame = (ChildFrame *)alder_domain_alloc(
        &domain, sizeof(ChildFrame), _Alignof(ChildFrame));
    ChildFrame *slow_frame = (ChildFrame *)alder_domain_alloc(
        &domain, sizeof(ChildFrame), _Alignof(ChildFrame));
    CHECK(parent_frame != NULL && fast_frame != NULL && slow_frame != NULL);
    memset(parent_frame, 0, sizeof *parent_frame);
    memset(fast_frame, 0, sizeof *fast_frame);
    memset(slow_frame, 0, sizeof *slow_frame);

    AlderTask *fast = alder_task_create(UINT64_C(0), fast_step, fast_frame,
                                        &domain);
    AlderTask *slow = alder_task_create(UINT64_C(0), slow_step, slow_frame,
                                        &domain);
    AlderTask *parent = alder_task_create(UINT64_C(0), parent_step,
                                          parent_frame, &domain);
    CHECK(fast != NULL && slow != NULL && parent != NULL);
    fast_id = alder_task_handle(fast);
    slow_id = alder_task_handle(slow);
    alder_task_start(fast);
    alder_task_start(slow);
    alder_task_start(parent);

    CHECK(alder_executor_run(NULL));
    CHECK(parent_done == 1);
    CHECK(winner_first == 1);
    CHECK(winner_value == UINT64_C(7));
    CHECK(loser_cancelled == 1);

    /* Both children were released by the await result handoffs. */
    alder_task_release(alder_task_handle(parent));
    alder_domain_destroy(&domain);
    return failures == 0 ? 0 : 1;
}