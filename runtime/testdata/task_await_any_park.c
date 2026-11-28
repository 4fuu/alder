/* Two-child await.any through the parked path: the parent registers both
 * children and parks before either completes, the second child wins on the
 * virtual clock, and the resumed call claims that winner. The cancelled
 * first child is then awaited normally. */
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
    uint64_t delay;
    uint32_t state;
} ChildFrame;

typedef struct {
    uint32_t state;
} ParentFrame;

static uint64_t first_id;
static uint64_t second_id;
static uint64_t winner_value;
static int winner_first;
static int loser_cancelled;
static int parent_done;

static AlderStepStatus child_step(AlderTask *task, AlderDomain *results,
                                  void *frame_ptr, AlderDomain *frame_domain) {
    (void)task;
    (void)results;
    (void)frame_domain;
    ChildFrame *frame = (ChildFrame *)frame_ptr;
    if (alder_task_cancelled()) {
        return ALDER_STEP_CANCELLED;
    }
    if (frame->state == 0) {
        frame->state = 1;
        if (!alder_timer_in(frame->delay)) {
            return ALDER_STEP_DONE;
        }
        return ALDER_STEP_PARK;
    }
    return ALDER_STEP_DONE;
}

static AlderStepStatus winner_taken(ParentFrame *frame) {
    winner_value = *(const uint64_t *)alder_task_await_result_slice(0).data;
    alder_task_release_awaited();
    alder_task_cancel(first_id);
    if (!alder_task_await(first_id)) {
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
        if (!alder_task_await_any(first_id, second_id)) {
            frame->state = 1;
            return ALDER_STEP_PARK;
        }
        winner_first = 1;
        return winner_taken(frame);
    }
    if (frame->state == 1) {
        /* The resumed call claims the recorded winner instead of
         * registering again; false means the second child won. */
        winner_first = alder_task_await_any(first_id, second_id) ? 1 : 0;
        return winner_taken(frame);
    }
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
    ChildFrame *first_frame = (ChildFrame *)alder_domain_alloc(
        &domain, sizeof(ChildFrame), _Alignof(ChildFrame));
    ChildFrame *second_frame = (ChildFrame *)alder_domain_alloc(
        &domain, sizeof(ChildFrame), _Alignof(ChildFrame));
    CHECK(parent_frame != NULL && first_frame != NULL && second_frame != NULL);
    memset(parent_frame, 0, sizeof *parent_frame);
    memset(first_frame, 0, sizeof *first_frame);
    memset(second_frame, 0, sizeof *second_frame);
    first_frame->value = UINT64_C(7);
    first_frame->delay = UINT64_C(2000);
    second_frame->value = UINT64_C(9);
    second_frame->delay = UINT64_C(500);

    AlderTask *first = alder_task_create(UINT64_C(0), child_step, first_frame,
                                         &domain);
    AlderTask *second = alder_task_create(UINT64_C(0), child_step, second_frame,
                                          &domain);
    AlderTask *parent = alder_task_create(UINT64_C(0), parent_step,
                                          parent_frame, &domain);
    CHECK(first != NULL && second != NULL && parent != NULL);
    first_id = alder_task_handle(first);
    second_id = alder_task_handle(second);
    alder_task_start(parent);
    alder_task_start(first);
    alder_task_start(second);

    CHECK(alder_executor_run(NULL));
    CHECK(parent_done == 1);
    CHECK(winner_first == 0);
    CHECK(winner_value == UINT64_C(9));
    CHECK(loser_cancelled == 1);

    alder_task_release(alder_task_handle(parent));
    alder_domain_destroy(&domain);
    return failures == 0 ? 0 : 1;
}