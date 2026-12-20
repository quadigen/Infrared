#pragma once
#include <stdint.h>

typedef struct Vec2 {
    float x;
    float y;
} Vec2;

typedef struct Color {
    uint8_t r;
    uint8_t g;
    uint8_t b;
    uint8_t a;
} Color;

float addf(float a, float b);
void drawCircleV(Vec2 center, float radius, Color color);
void drawCircleBatch(Vec2 center, float radius, Color color, uint64_t count);
void resetDrawCount(void);
uint64_t getDrawCount(void);

typedef struct Entity {
    double x;
    double y;
    double vx;
    double vy;
} Entity;
