import { useEffect, useId, useRef } from "react";
import { INSTITUTE_RIDGE_PATH } from "./institute-ridge";
import { createLoginSceneAnimation, type LoginMotionState } from "./login-scene-animation";

/** 登录页私有装饰：复用研究院山形，沿纵深排列为发光等高线。 */
export function LoginScene({ paused, onStateChange }: { paused: boolean; onStateChange: (state: LoginMotionState) => void }) {
    const id = useId();
    const ridgeId = `${id}-ridge`;
    const lineId = `${id}-line`;
    const haloId = `${id}-halo`;
    const fadeId = `${id}-fade`;
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const ridgeRef = useRef<SVGPathElement>(null);
    const stageRef = useRef<HTMLDivElement>(null);
    const controller = useRef<ReturnType<typeof createLoginSceneAnimation> | null>(null);
    const pausedRef = useRef(paused);
    pausedRef.current = paused;

    useEffect(() => {
        const canvas = canvasRef.current;
        const ridge = ridgeRef.current;
        const stage = stageRef.current;
        const interaction = stage?.closest<HTMLElement>(".platform-login-brand");
        if (!canvas || !ridge || !stage || !interaction) return;
        const animation = createLoginSceneAnimation({ canvas, ridge, stage, interaction, paused: pausedRef.current, onStateChange });
        controller.current = animation;
        return () => { animation.dispose(); controller.current = null; };
    }, [onStateChange]);

    useEffect(() => { controller.current?.setPaused(paused); }, [paused]);

    return (
        <div className="platform-login-landscape" aria-hidden="true">
            <div className="platform-login-scene-stage" ref={stageRef}>
            <svg className="platform-login-scene" viewBox="0 0 1000 510" preserveAspectRatio="none" focusable="false">
                <defs>
                    <path id={ridgeId} ref={ridgeRef} d={INSTITUTE_RIDGE_PATH} />
                    <linearGradient id={lineId} x1="0" y1="1" x2="1" y2="0">
                        <stop offset="0" stopColor="var(--login-scene-blue)" stopOpacity=".12" />
                        <stop offset=".48" stopColor="var(--login-scene-blue)" />
                        <stop offset=".76" stopColor="var(--login-cyan)" />
                        <stop offset="1" stopColor="var(--login-cyan)" stopOpacity=".24" />
                    </linearGradient>
                    <radialGradient id={haloId}>
                        <stop stopColor="var(--login-scene-blue)" stopOpacity=".2" />
                        <stop offset="1" stopColor="var(--login-scene-blue)" stopOpacity="0" />
                    </radialGradient>
                    <linearGradient id={fadeId} x1="0" y1="0" x2="0" y2="1">
                        <stop stopColor="var(--login-cyan)" stopOpacity="0" />
                        <stop offset=".65" stopColor="var(--login-cyan)" stopOpacity=".18" />
                        <stop offset="1" stopColor="var(--login-cyan)" stopOpacity="0" />
                    </linearGradient>
                </defs>
                <ellipse className="platform-login-scene-halo" cx="510" cy="302" rx="475" ry="200" fill={`url(#${haloId})`} />
                <g className="platform-login-scene-grid" fill="none" stroke={`url(#${fadeId})`}>
                    {Array.from({ length: 12 }, (_, index) => (
                        <path key={index} d={`M${320 + index * 28} 160 L${-240 + index * 140} 510`} />
                    ))}
                    {[235, 260, 292, 334, 389, 460].map(y => <path key={y} d={`M0 ${y} H1000`} />)}
                </g>
                <g className="platform-login-scene-orbits" fill="none">
                    <ellipse cx="520" cy="332" rx="365" ry="92" />
                    <ellipse cx="520" cy="332" rx="416" ry="116" strokeDasharray="3 12" />
                    <path d="M104 332h32m768 0h32M520 206v18m0 216v18" />
                </g>
                <g className="platform-login-scene-ridges" transform="translate(70 34) matrix(2.65 -.32 .72 .86 0 0)" fill="none" stroke={`url(#${lineId})`} strokeWidth=".65">
                    {Array.from({ length: 20 }, (_, index) => (
                        <use key={index} href={`#${ridgeId}`} transform={`translate(0 ${index * 6})`} opacity={.75 - index * .028} />
                    ))}
                    <use className="platform-login-scene-crest" href={`#${ridgeId}`} strokeWidth="1" />
                </g>
                <g className="platform-login-scene-points">
                    <circle cx="155" cy="332" r="3" />
                    <circle cx="840" cy="377" r="2" />
                    <circle cx="520" cy="424" r="3" />
                    <path d="M212 136v10m-5-5h10M803 249v10m-5-5h10M368 429v10m-5-5h10" />
                </g>
            </svg>
            <canvas className="platform-login-particles" ref={canvasRef} />
            </div>
        </div>
    );
}
