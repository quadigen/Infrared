package main

import "core:fmt"
import "core:time"

foreign import fixture "system:fixture"

Vec2 :: struct {
    x: f32,
    y: f32,
}

Color :: struct {
    r: u8,
    g: u8,
    b: u8,
    a: u8,
}

Entity :: struct {
    x: f64,
    y: f64,
    vx: f64,
    vy: f64,
}

@(default_calling_convention = "c")
foreign fixture {
    addf :: proc(a, b: f32) -> f32 ---
    drawCircleV :: proc(center: Vec2, radius: f32, color: Color) ---
    drawCircleBatch :: proc(center: Vec2, radius: f32, color: Color, count: u64) ---
    resetDrawCount :: proc() ---
    getDrawCount :: proc() -> u64 ---
}

SAMPLES :: 5
SCALAR_ITERATIONS :: 1_000_000
DRAW_ITERATIONS :: 500_000
PURE_ITERATIONS :: 10_000_000
ENTITY_COUNT :: 32_768
ENTITY_STEPS :: 16

median :: proc(values: [SAMPLES]f64) -> f64 {
    sorted := values
    for i in 0..<SAMPLES {
        for j in i+1..<SAMPLES {
            if sorted[j] < sorted[i] {
                sorted[i], sorted[j] = sorted[j], sorted[i]
            }
        }
    }
    return sorted[SAMPLES/2]
}

reset_entities :: proc(entities: []Entity) {
    for i in 0..<len(entities) {
        entities[i].x = f64(i % 127) * 0.125
        entities[i].y = f64(i % 113) * 0.25
        entities[i].vx = f64(i % 17) * 0.001
        entities[i].vy = f64(i % 19) * 0.001
    }
}

update_entities :: proc(entities: []Entity) -> f64 {
    checksum: f64
    for _ in 0..<ENTITY_STEPS {
        for i in 0..<len(entities) {
            entity := &entities[i]
            entity.x += entity.vx
            entity.y += entity.vy
            entity.vx += 0.0001
            entity.vy -= 0.0001
            checksum += entity.x + entity.y
        }
    }
    return checksum
}

main :: proc() {
    center := Vec2{1.25, 2.5}
    color := Color{255, 128, 64, 255}
    entities := make([]Entity, ENTITY_COUNT)
    defer delete(entities)

    scalar_samples: [SAMPLES]f64
    draw_samples: [SAMPLES]f64
    batch_samples: [SAMPLES]f64
    pure_samples: [SAMPLES]f64
    entity_samples: [SAMPLES]f64

    scalar_checksum: f32
    for sample in 0..<SAMPLES {
        start := time.tick_now()
        sum: f32
        for _ in 0..<SCALAR_ITERATIONS {
            sum += addf(1.25, 2.5)
        }
        elapsed := time.duration_nanoseconds(time.tick_diff(start, time.tick_now()))
        scalar_samples[sample] = f64(elapsed) / f64(SCALAR_ITERATIONS)
        scalar_checksum = sum
    }

    resetDrawCount()
    for sample in 0..<SAMPLES {
        start := time.tick_now()
        for _ in 0..<DRAW_ITERATIONS {
            drawCircleV(center, 3.0, color)
        }
        elapsed := time.duration_nanoseconds(time.tick_diff(start, time.tick_now()))
        draw_samples[sample] = f64(elapsed) / f64(DRAW_ITERATIONS)
    }
    individual_draw_count := getDrawCount()

    resetDrawCount()
    for sample in 0..<SAMPLES {
        start := time.tick_now()
        drawCircleBatch(center, 3.0, color, u64(DRAW_ITERATIONS))
        elapsed := time.duration_nanoseconds(time.tick_diff(start, time.tick_now()))
        batch_samples[sample] = f64(elapsed) / f64(DRAW_ITERATIONS)
    }
    batch_draw_count := getDrawCount()

    pure_checksum: f64
    for sample in 0..<SAMPLES {
        start := time.tick_now()
        sum: f64
        for i in 1..=PURE_ITERATIONS {
            sum += f64(i % 7) * 0.25
        }
        elapsed := time.duration_nanoseconds(time.tick_diff(start, time.tick_now()))
        pure_samples[sample] = f64(elapsed) / f64(PURE_ITERATIONS)
        pure_checksum = sum
    }

    entity_checksum: f64
    for sample in 0..<SAMPLES {
        reset_entities(entities)
        start := time.tick_now()
        entity_checksum = update_entities(entities)
        elapsed := time.duration_nanoseconds(time.tick_diff(start, time.tick_now()))
        entity_samples[sample] = f64(elapsed) / f64(ENTITY_COUNT * ENTITY_STEPS)
    }

    fmt.println("runtime=Odin")
    fmt.printf("scalar_addf median_ns_per_call=%.2f calls_per_ms=%.2f checksum=%.1f\n",
        median(scalar_samples), 1_000_000.0/median(scalar_samples), scalar_checksum)
    fmt.printf("struct_drawCircleV median_ns_per_call=%.2f calls_per_ms=%.2f verified_calls=%d\n",
        median(draw_samples), 1_000_000.0/median(draw_samples), individual_draw_count)
    fmt.printf("batched_drawCircleV median_ns_per_item=%.2f items_per_ms=%.2f verified_items=%d\n",
        median(batch_samples), 1_000_000.0/median(batch_samples), batch_draw_count)
    fmt.printf("entity_update median_ns_per_entity_step=%.2f entity_steps_per_ms=%.2f checksum=%.1f\n",
        median(entity_samples), 1_000_000.0/median(entity_samples), entity_checksum)
    fmt.printf("pure_loop median_ns_per_iteration=%.2f iterations_per_ms=%.2f checksum=%.1f\n",
        median(pure_samples), 1_000_000.0/median(pure_samples), pure_checksum)
}
