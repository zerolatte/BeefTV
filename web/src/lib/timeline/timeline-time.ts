/** 时间线编辑、吸附和播放头共享整数毫秒，避免像素换算的浮点数进入保存正文。 */
export function quantizeTimelineMs(value: number): number {
    return Math.round(value);
}
