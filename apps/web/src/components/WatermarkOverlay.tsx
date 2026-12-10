import type { WatermarkPolicy } from "@aerotest/protocol";
import React, { useEffect, useMemo, useState } from "react";
import { getDetectedClientIp, getWatermarkPolicy } from "../lib/api";
import { useWorkspaceStore } from "../stores/workspaceStore";

export interface WatermarkOverlayProps {
  policy?: WatermarkPolicy | null;
  username?: string | null;
  clientIp?: string | null;
}

function formatWatermarkTimestamp(ms: number): string {
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(
    d.getHours()
  )}:${pad(d.getMinutes())}`;
}

const GRID_INDICES = Array.from({ length: 18 }, (_, i) => i);

export const WatermarkOverlay: React.FC<WatermarkOverlayProps> = ({
  policy: externalPolicy,
  username,
  clientIp,
}) => {
  const workspaceId = useWorkspaceStore((s) => s.workspaceId);
  const [fetchedPolicy, setFetchedPolicy] = useState<WatermarkPolicy | null>(
    null
  );
  const [nowMs, setNowMs] = useState<number>(() => Date.now());

  useEffect(() => {
    if (externalPolicy !== undefined) {
      return;
    }
    let cancelled = false;
    void getWatermarkPolicy()
      .then((loaded) => {
        if (!cancelled) {
          setFetchedPolicy(loaded);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setFetchedPolicy(null);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [externalPolicy, workspaceId]);

  const policy = externalPolicy !== undefined ? externalPolicy : fetchedPolicy;

  useEffect(() => {
    if (!policy?.enabled || !policy.showTimestamp) {
      return;
    }
    const timer = setInterval(() => {
      setNowMs(Date.now());
    }, 30_000);
    return () => clearInterval(timer);
  }, [policy?.enabled, policy?.showTimestamp]);

  const watermarkLine = useMemo(() => {
    if (!policy?.enabled) {
      return "";
    }
    const parts: string[] = [];
    if (policy.showUsername) {
      parts.push((username || "").trim() || "AeroTest User");
    }
    if (policy.showIp) {
      const ip = (clientIp || getDetectedClientIp() || "").trim();
      if (ip) {
        parts.push(ip);
      }
    }
    if (policy.showTimestamp) {
      parts.push(formatWatermarkTimestamp(nowMs));
    }
    if (policy.customText && policy.customText.trim()) {
      parts.push(policy.customText.trim());
    }
    return parts.join(" · ") || "AeroTest Confidential";
  }, [policy, username, clientIp, nowMs]);

  if (!policy?.enabled) {
    return null;
  }

  const safeOpacity = Math.min(1, Math.max(0.04, policy.opacity || 0.18));

  return (
    <div
      aria-hidden="true"
      data-testid="watermark-overlay"
      style={{ opacity: safeOpacity }}
      className="pointer-events-none absolute inset-0 z-30 overflow-hidden select-none"
    >
      <div
        style={{ transform: "rotate(-22deg)" }}
        className="-inset-12 absolute grid grid-cols-2 content-around justify-items-center gap-x-8 gap-y-12 p-4"
      >
        {GRID_INDICES.map((idx) => (
          <span
            key={idx}
            className="whitespace-nowrap font-mono text-[11px] font-semibold tracking-wide text-white drop-shadow-[0_1px_2px_rgba(0,0,0,0.85)]"
          >
            {watermarkLine}
          </span>
        ))}
      </div>
    </div>
  );
};
