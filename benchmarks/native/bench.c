#include "bench.h"

static volatile uint64_t draw_count = 0;
static volatile float scalar_sink = 0.0f;

float addf(float a, float b) {
    float result = a + b;
    scalar_sink = result;
    return result;
}

void drawCircleV(Vec2 center, float radius, Color color) {
    draw_count++;
    scalar_sink = center.x + center.y + radius + (float)color.r;
}

void drawCircleBatch(Vec2 center, float radius, Color color, uint64_t count) {
    for (uint64_t i = 0; i < count; ++i) {
        drawCircleV(center, radius, color);
    }
}

void resetDrawCount(void) {
    draw_count = 0;
}

uint64_t getDrawCount(void) {
    return draw_count;
}
