#define _POSIX_C_SOURCE 200809L
#include "bench.h"

#include <stdio.h>
#include <time.h>

enum {
    SAMPLES = 5,
    SCALAR_ITERATIONS = 1000000,
    DRAW_ITERATIONS = 500000,
    PURE_ITERATIONS = 10000000,
    ENTITY_COUNT = 32768,
    ENTITY_STEPS = 16
};

static Entity entities[ENTITY_COUNT];

static double median(double values[SAMPLES]) {
    double sorted[SAMPLES];
    for (int i = 0; i < SAMPLES; ++i) sorted[i] = values[i];
    for (int i = 0; i < SAMPLES; ++i) {
        for (int j = i + 1; j < SAMPLES; ++j) {
            if (sorted[j] < sorted[i]) {
                double tmp = sorted[i];
                sorted[i] = sorted[j];
                sorted[j] = tmp;
            }
        }
    }
    return sorted[SAMPLES / 2];
}

static long long now_ns(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC_RAW, &ts);
    return (long long)ts.tv_sec * 1000000000LL + ts.tv_nsec;
}

static void reset_entities(void) {
    for (int i = 0; i < ENTITY_COUNT; ++i) {
        entities[i].x = (double)(i % 127) * 0.125;
        entities[i].y = (double)(i % 113) * 0.25;
        entities[i].vx = (double)(i % 17) * 0.001;
        entities[i].vy = (double)(i % 19) * 0.001;
    }
}

static double update_entities(void) {
    double checksum = 0.0;
    for (int step = 0; step < ENTITY_STEPS; ++step) {
        for (int i = 0; i < ENTITY_COUNT; ++i) {
            Entity *entity = &entities[i];
            entity->x += entity->vx;
            entity->y += entity->vy;
            entity->vx += 0.0001;
            entity->vy -= 0.0001;
            checksum += entity->x + entity->y;
        }
    }
    return checksum;
}

int main(void) {
    Vec2 center = {1.25f, 2.5f};
    Color color = {255, 128, 64, 255};
    double scalar[SAMPLES], draw[SAMPLES], batch[SAMPLES], pure[SAMPLES], entity[SAMPLES];
    volatile float scalar_checksum = 0.0f;
    volatile double pure_checksum = 0.0;
    volatile double entity_checksum = 0.0;

    for (int sample = 0; sample < SAMPLES; ++sample) {
        long long start = now_ns();
        float sum = 0.0f;
        for (int i = 0; i < SCALAR_ITERATIONS; ++i) {
            sum += addf(1.25f, 2.5f);
        }
        scalar[sample] = (double)(now_ns() - start) / SCALAR_ITERATIONS;
        scalar_checksum = sum;
    }

    resetDrawCount();
    for (int sample = 0; sample < SAMPLES; ++sample) {
        long long start = now_ns();
        for (int i = 0; i < DRAW_ITERATIONS; ++i) {
            drawCircleV(center, 3.0f, color);
        }
        draw[sample] = (double)(now_ns() - start) / DRAW_ITERATIONS;
    }
    uint64_t individual_draw_count = getDrawCount();

    resetDrawCount();
    for (int sample = 0; sample < SAMPLES; ++sample) {
        long long start = now_ns();
        drawCircleBatch(center, 3.0f, color, DRAW_ITERATIONS);
        batch[sample] = (double)(now_ns() - start) / DRAW_ITERATIONS;
    }
    uint64_t batch_draw_count = getDrawCount();

    for (int sample = 0; sample < SAMPLES; ++sample) {
        long long start = now_ns();
        double sum = 0.0;
        for (int i = 1; i <= PURE_ITERATIONS; ++i) {
            sum += (double)(i % 7) * 0.25;
        }
        pure[sample] = (double)(now_ns() - start) / PURE_ITERATIONS;
        pure_checksum = sum;
    }

    for (int sample = 0; sample < SAMPLES; ++sample) {
        reset_entities();
        long long start = now_ns();
        entity_checksum = update_entities();
        entity[sample] = (double)(now_ns() - start) / (ENTITY_COUNT * ENTITY_STEPS);
    }

    printf("runtime=C baseline\n");
    printf("scalar_addf median_ns_per_call=%.2f calls_per_ms=%.2f checksum=%.1f\n",
        median(scalar), 1000000.0 / median(scalar), scalar_checksum);
    printf("struct_drawCircleV median_ns_per_call=%.2f calls_per_ms=%.2f verified_calls=%llu\n",
        median(draw), 1000000.0 / median(draw), (unsigned long long)individual_draw_count);
    printf("batched_drawCircleV median_ns_per_item=%.2f items_per_ms=%.2f verified_items=%llu\n",
        median(batch), 1000000.0 / median(batch), (unsigned long long)batch_draw_count);
    printf("entity_update median_ns_per_entity_step=%.2f entity_steps_per_ms=%.2f checksum=%.1f\n",
        median(entity), 1000000.0 / median(entity), entity_checksum);
    printf("pure_loop median_ns_per_iteration=%.2f iterations_per_ms=%.2f checksum=%.1f\n",
        median(pure), 1000000.0 / median(pure), pure_checksum);
    return 0;
}
