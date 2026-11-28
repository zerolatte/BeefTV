export type LoginMotionState = "running" | "paused" | "reduced" | "unavailable";

type SceneOptions = {
    canvas: HTMLCanvasElement;
    ridge: SVGPathElement;
    stage: HTMLDivElement;
    interaction: HTMLElement;
    paused: boolean;
    onStateChange: (state: LoginMotionState) => void;
};

const WIDTH = 1000;
const HEIGHT = 510;
const SAMPLE_COUNT = 640;
const LAYERS = 20;
const TAU = Math.PI * 2;
const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

/** 独立管理画面时钟、绘制和资源释放；React 不参与逐帧更新。 */
export function createLoginSceneAnimation({ canvas, ridge, stage, interaction, paused, onStateChange }: SceneOptions) {
    const context = canvas.getContext("2d");
    if (!context) {
        onStateChange("unavailable");
        return { setPaused() {}, dispose() {} };
    }
    const ctx = context;
    const samples = new Float32Array((SAMPLE_COUNT + 1) * 2);
    try {
        const length = ridge.getTotalLength();
        for (let index = 0; index <= SAMPLE_COUNT; index++) {
            const point = ridge.getPointAtLength(length * index / SAMPLE_COUNT);
            samples[index * 2] = point.x;
            samples[index * 2 + 1] = point.y;
        }
    } catch {
        onStateChange("unavailable");
        return { setPaused() {}, dispose() {} };
    }
    const tokens = getComputedStyle(canvas);
    const cyan = tokens.getPropertyValue("--login-cyan").trim();
    const blue = tokens.getPropertyValue("--login-scene-blue").trim();
    const ink = tokens.getPropertyValue("--login-ink").trim();
    const reduced = matchMedia("(prefers-reduced-motion: reduce)");
    const mobile = matchMedia("(max-width: 720px)");
    const finePointer = matchMedia("(hover: hover) and (pointer: fine)");
    let state: LoginMotionState;
    let visible = false;
    let disposed = false;
    let frame = 0;
    let lastTimestamp = 0;
    let elapsed = 0;
    let scaleX = 1;
    let scaleY = 1;
    let sized = false;
    let pointerX = 0;
    let pointerY = 0;
    let targetX = 0;
    let targetY = 0;
    let pointerPosition: { x: number; y: number } | undefined;
    const particles = Array.from({ length: 600 }, (_, index) => ({
        phase: ((index * .61803398875) % 1),
        layer: index % LAYERS,
        speed: .018 + (index % 7) * .003,
        spreadX: Math.sin(index * 12.9898) * 300,
        spreadY: Math.cos(index * 7.233) * 220,
        radius: index % 9 === 0 ? 2.5 : 1.25,
    }));

    function pointAt(phase: number, layer: number, time: number) {
        const sample = ((phase % 1 + 1) % 1) * SAMPLE_COUNT;
        const index = Math.floor(sample);
        const fraction = sample - index;
        const x = samples[index * 2] + (samples[(index + 1) * 2] - samples[index * 2]) * fraction;
        const y = samples[index * 2 + 1] + (samples[(index + 1) * 2 + 1] - samples[index * 2 + 1]) * fraction + layer * 6;
        return {
            x: 70 + 2.65 * x + .72 * y + pointerX * layer * .28,
            y: 34 - .32 * x + .86 * y + Math.sin(time * TAU / 6 + layer * .23) * 8 + pointerY * layer * .16,
        };
    }

    function draw(time: number, still = false) {
        if (!sized) return;
        ctx.setTransform(1, 0, 0, 1, 0, 0);
        ctx.clearRect(0, 0, canvas.width, canvas.height);
        ctx.setTransform(scaleX, 0, 0, scaleY, 0, 0);
        const progress = still ? 1 : 1 - Math.pow(1 - clamp(time / 1.2, 0, 1), 3);
        const scanX = ((time / 4) % 1) * 1220 - 110;
        const wave = ctx.createLinearGradient(50, 0, 960, 0);
        wave.addColorStop(0, blue);
        wave.addColorStop(.6, cyan);
        wave.addColorStop(1, blue);
        ctx.strokeStyle = wave;
        ctx.lineWidth = .9;
        // 静态 SVG 为降级底图；动态轮廓和粒子共用同一采样数据。
        for (let layer = 0; layer < LAYERS; layer++) {
            ctx.globalAlpha = (.48 - layer * .016) * progress;
            ctx.beginPath();
            for (let sample = 0; sample <= SAMPLE_COUNT; sample += 4) {
                const p = pointAt(sample / SAMPLE_COUNT, layer, time);
                if (sample === 0) ctx.moveTo(p.x, p.y);
                else ctx.lineTo(p.x, p.y);
            }
            ctx.stroke();
        }
        // 宽光带与轮廓高亮相配合，扫描过程不改变文字亮度。
        if (!still) {
            const scan = ctx.createLinearGradient(scanX - 60, 0, scanX + 60, 0);
            scan.addColorStop(0, "transparent");
            scan.addColorStop(.5, cyan);
            scan.addColorStop(1, "transparent");
            ctx.fillStyle = scan;
            ctx.globalAlpha = .055 * progress;
            ctx.beginPath();
            ctx.moveTo(scanX - 60, 60);
            ctx.lineTo(scanX + 60, 60);
            ctx.lineTo(scanX + 130, 445);
            ctx.lineTo(scanX - 130, 445);
            ctx.fill();
        }
        const count = mobile.matches ? 160 : particles.length;
        for (let index = 0; index < count; index++) {
            const particle = particles[index];
            const phase = particle.phase + time * particle.speed;
            const p = pointAt(phase, particle.layer, time);
            const tail = pointAt(phase - .004, particle.layer, time);
            p.x += particle.spreadX * (1 - progress);
            p.y += particle.spreadY * (1 - progress);
            const scanPower = still ? 0 : Math.max(0, 1 - Math.abs(p.x - scanX) / 85);
            let pointerPower = 0;
            if (pointerPosition && !still) {
                const dx = p.x - pointerPosition.x;
                const dy = p.y - pointerPosition.y;
                const distance = Math.hypot(dx, dy);
                pointerPower = Math.max(0, 1 - distance / 110);
                p.x += dx / Math.max(1, distance) * pointerPower * 12;
                p.y += dy / Math.max(1, distance) * pointerPower * 8;
            }
            ctx.globalAlpha = (.38 + .32 * Math.sin(particle.phase * TAU + time) ** 2 + scanPower * .3) * Math.min(1, progress + .2);
            ctx.strokeStyle = particle.layer % 3 === 0 ? blue : cyan;
            ctx.lineWidth = 1.2;
            ctx.beginPath();
            ctx.moveTo(tail.x, tail.y);
            ctx.lineTo(p.x, p.y);
            if (progress === 1) ctx.stroke();
            ctx.fillStyle = scanPower > .5 || pointerPower > .4 ? ink : cyan;
            ctx.beginPath();
            ctx.arc(p.x, p.y, particle.radius + scanPower * 2 + pointerPower * 1.5, 0, TAU);
            ctx.fill();
        }
        // 只旋转轨道中的弧段和光点，椭圆投影平面保持稳定。
        for (let orbit = 0; orbit < 2; orbit++) {
            const rx = orbit === 0 ? 365 : 416;
            const ry = orbit === 0 ? 92 : 116;
            const angle = time * TAU / (orbit === 0 ? 10 : -16) + orbit * Math.PI;
            for (let segment = 0; segment < 28; segment++) {
                const a = angle - segment * .016;
                ctx.globalAlpha = (1 - segment / 28) * .8;
                ctx.strokeStyle = orbit === 0 ? cyan : blue;
                ctx.lineWidth = 2.5;
                ctx.beginPath();
                ctx.ellipse(520, 332, rx, ry, 0, a - .02, a);
                ctx.stroke();
            }
            const x = 520 + Math.cos(angle) * rx;
            const y = 332 + Math.sin(angle) * ry;
            ctx.fillStyle = cyan;
            ctx.globalAlpha = .12;
            ctx.beginPath(); ctx.arc(x, y, 11, 0, TAU); ctx.fill();
            ctx.globalAlpha = 1;
            ctx.fillStyle = ink;
            ctx.beginPath(); ctx.arc(x, y, 3, 0, TAU); ctx.fill();
        }
        ctx.globalAlpha = 1;
    }

    function tick(timestamp: number) {
        frame = 0;
        if (disposed || state !== "running") return;
        const interval = mobile.matches ? 1000 / 30 : 1000 / 60;
        const delta = lastTimestamp ? timestamp - lastTimestamp : interval;
        if (delta >= interval - .8) {
            elapsed += Math.min(delta, 50) / 1000;
            lastTimestamp = timestamp;
            const ease = 1 - Math.exp(-delta / 120);
            pointerX += (targetX - pointerX) * ease;
            pointerY += (targetY - pointerY) * ease;
            stage.style.transform = `translate3d(${pointerX * 12}px, ${pointerY * 8}px, 0) rotateX(${-pointerY * 3}deg) rotateY(${pointerX * 3}deg)`;
            draw(elapsed);
        }
        frame = requestAnimationFrame(tick);
    }

    function resetPointer() {
        targetX = 0;
        targetY = 0;
        pointerPosition = undefined;
    }

    function sync() {
        if (disposed) return;
        const next: LoginMotionState = reduced.matches ? "reduced" : paused || document.hidden || !visible || !sized ? "paused" : "running";
        if (state === next) return;
        state = next;
        onStateChange(state);
        cancelAnimationFrame(frame);
        frame = 0;
        lastTimestamp = 0;
        if (state === "running") frame = requestAnimationFrame(tick);
        else resetPointer();
        if (state === "reduced") {
            pointerX = pointerY = 0;
            stage.style.removeProperty("transform");
            draw(1.2, true);
        }
    }

    function resize() {
        if (disposed) return;
        const rect = canvas.getBoundingClientRect();
        // 读取布局尺寸，避免视差缩放反馈到画布像素尺寸。
        const width = canvas.clientWidth;
        const height = canvas.clientHeight;
        sized = width > 0 && height > 0 && rect.width > 0;
        const dpr = Math.min(devicePixelRatio || 1, 2);
        canvas.width = Math.round(width * dpr);
        canvas.height = Math.round(height * dpr);
        scaleX = canvas.width / WIDTH;
        scaleY = canvas.height / HEIGHT;
        draw(reduced.matches ? 1.2 : elapsed, reduced.matches);
        sync();
    }

    function move(event: PointerEvent) {
        if (state !== "running" || mobile.matches || !finePointer.matches || event.pointerType !== "mouse") return;
        const bounds = interaction.getBoundingClientRect();
        const scene = canvas.getBoundingClientRect();
        targetX = clamp((event.clientX - bounds.left) / bounds.width * 2 - 1, -1, 1);
        targetY = clamp((event.clientY - bounds.top) / bounds.height * 2 - 1, -1, 1);
        pointerPosition = { x: (event.clientX - scene.left) / scene.width * WIDTH, y: (event.clientY - scene.top) / scene.height * HEIGHT };
    }

    function mediaChanged() {
        resetPointer();
        pointerX = pointerY = 0;
        stage.style.removeProperty("transform");
        resize();
    }

    const sizeObserver = new ResizeObserver(resize);
    const visibilityObserver = new IntersectionObserver(([entry]) => { visible = entry.isIntersecting; sync(); });
    sizeObserver.observe(canvas);
    visibilityObserver.observe(canvas);
    document.addEventListener("visibilitychange", sync);
    reduced.addEventListener("change", sync);
    mobile.addEventListener("change", mediaChanged);
    finePointer.addEventListener("change", mediaChanged);
    interaction.addEventListener("pointermove", move);
    interaction.addEventListener("pointerleave", resetPointer);
    interaction.addEventListener("pointercancel", resetPointer);
    window.addEventListener("blur", resetPointer);
    window.addEventListener("resize", resize);
    resize();

    return {
        setPaused(value: boolean) { paused = value; sync(); },
        dispose() {
            disposed = true;
            cancelAnimationFrame(frame);
            sizeObserver.disconnect();
            visibilityObserver.disconnect();
            document.removeEventListener("visibilitychange", sync);
            reduced.removeEventListener("change", sync);
            mobile.removeEventListener("change", mediaChanged);
            finePointer.removeEventListener("change", mediaChanged);
            interaction.removeEventListener("pointermove", move);
            interaction.removeEventListener("pointerleave", resetPointer);
            interaction.removeEventListener("pointercancel", resetPointer);
            window.removeEventListener("blur", resetPointer);
            window.removeEventListener("resize", resize);
            stage.style.removeProperty("transform");
        },
    };
}
