declare module "jmuxer" {
  export interface JMuxerFeedData {
    video?: Uint8Array;
    audio?: Uint8Array;
    duration?: number;
    compositionTimeOffset?: number;
    isLastVideoFrameComplete?: boolean;
  }

  export interface JMuxerOptions {
    node: string | HTMLVideoElement;
    mode?: "video" | "audio" | "both";
    videoCodec?: "H264" | "H265";
    flushingTime?: number;
    maxDelay?: number;
    clearBuffer?: boolean;
    fps?: number;
    readFpsFromTrack?: boolean;
    live?: boolean;
    debug?: boolean;
    onReady?: () => void;
    onError?: (err: unknown) => void;
    onUnsupportedCodec?: (codec: string) => void;
    onMissingVideoFrames?: () => void;
  }

  export default class JMuxer {
    static isSupported(codec: string): boolean;
    constructor(options: JMuxerOptions);
    feed(data: JMuxerFeedData): void;
    reset(): void;
    destroy(): void;
  }
}
