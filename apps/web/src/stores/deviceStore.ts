import {
  type DevicePlatform,
  type DeviceSnapshot,
  type DeviceState,
  effectiveDevicePlatform,
  type HubEvent,
  isHarmonyOSDevice,
} from "@aerotest/protocol";
import { create } from "zustand";
import * as api from "../lib/api";

export type DeviceStateFilter = "ALL" | DeviceState;
export type DevicePlatformFilter = "ALL" | DevicePlatform;

export function getEffectivePlatform(dev: DeviceSnapshot): DevicePlatform {
  return effectiveDevicePlatform(dev);
}

const MIN_BACKOFF_MS = 500;
const MAX_BACKOFF_MS = 5000;

export interface DeviceStoreState {
  devices: Record<string, DeviceSnapshot>;
  loading: boolean;
  error: string | null;
  wsConnected: boolean;
  searchQuery: string;
  stateFilter: DeviceStateFilter;
  platformFilter: DevicePlatformFilter;

  loadDevices: () => Promise<void>;
  connectEvents: () => void;
  disconnect: () => void;
  renameAlias: (serial: string, alias: string) => Promise<DeviceSnapshot>;
  setSearchQuery: (query: string) => void;
  setStateFilter: (filter: DeviceStateFilter) => void;
  setPlatformFilter: (filter: DevicePlatformFilter) => void;
  reset: () => void;
}

const STATE_SORT_WEIGHT: Record<DeviceState, number> = {
  IDLE: 0,
  BUSY: 1,
  OFFLINE: 2,
};

export function selectOrderedDevices(
  devicesMap: Record<string, DeviceSnapshot>,
  searchQuery: string,
  stateFilter: DeviceStateFilter,
  platformFilter: DevicePlatformFilter = "ALL"
): DeviceSnapshot[] {
  const q = searchQuery.trim().toLowerCase();
  const list = Object.values(devicesMap).filter((dev) => {
    if (stateFilter !== "ALL" && dev.state !== stateFilter) {
      return false;
    }
    const plat = getEffectivePlatform(dev);
    const isHarmony = isHarmonyOSDevice(dev);
    if (platformFilter !== "ALL") {
      if (platformFilter === "harmonyos") {
        if (!isHarmony) {
          return false;
        }
      } else if (platformFilter === "android") {
        if (plat !== "android" || isHarmony) {
          return false;
        }
      } else if (plat !== platformFilter) {
        return false;
      }
    }
    if (!q) {
      return true;
    }
    const haystack = [
      dev.alias,
      dev.brand,
      dev.model,
      dev.serial,
      plat,
      isHarmony ? "harmonyos 鸿蒙" : "",
      dev.osVersion ?? "",
      dev.androidVersion,
      dev.agentId,
      dev.lease?.ownerName ?? "",
    ]
      .join(" ")
      .toLowerCase();
    return haystack.includes(q);
  });

  return list.sort((a, b) => {
    const wDiff = STATE_SORT_WEIGHT[a.state] - STATE_SORT_WEIGHT[b.state];
    if (wDiff !== 0) {
      return wDiff;
    }
    const nameA = (a.alias || `${a.brand} ${a.model}`).trim().toLowerCase();
    const nameB = (b.alias || `${b.brand} ${b.model}`).trim().toLowerCase();
    if (nameA !== nameB) {
      return nameA.localeCompare(nameB);
    }
    return a.serial.localeCompare(b.serial);
  });
}

let activeWs: WebSocket | null = null;
let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let connectionGen = 0;
let currentBackoffMs = MIN_BACKOFF_MS;

function clearReconnectTimer(): void {
  if (reconnectTimer !== null) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
}

function closeActiveWs(): void {
  if (activeWs !== null) {
    const ws = activeWs;
    activeWs = null;
    ws.onopen = null;
    ws.onmessage = null;
    ws.onerror = null;
    ws.onclose = null;
    try {
      ws.close(1000, "device_store_disconnect");
    } catch {
      // Ignore already-closed WebSocket errors
    }
  }
}

function snapshotArrayToMap(
  list: DeviceSnapshot[]
): Record<string, DeviceSnapshot> {
  const next: Record<string, DeviceSnapshot> = {};
  for (const d of list) {
    if (d && d.serial) {
      next[d.serial] = d;
    }
  }
  return next;
}

export const useDeviceStore = create<DeviceStoreState>((set, get) => ({
  devices: {},
  loading: false,
  error: null,
  wsConnected: false,
  searchQuery: "",
  stateFilter: "ALL",
  platformFilter: "ALL",

  loadDevices: async () => {
    set({ loading: true, error: null });
    try {
      const list = await api.listDevices();
      set({
        devices: snapshotArrayToMap(list),
        loading: false,
        error: null,
      });
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "加载设备列表失败";
      set({ loading: false, error: msg });
    }
  },

  connectEvents: () => {
    clearReconnectTimer();
    closeActiveWs();

    const gen = ++connectionGen;
    currentBackoffMs = MIN_BACKOFF_MS;

    const scheduleReconnect = () => {
      if (gen !== connectionGen) {
        return;
      }
      clearReconnectTimer();
      const delay = currentBackoffMs;
      currentBackoffMs = Math.min(MAX_BACKOFF_MS, currentBackoffMs * 2);
      reconnectTimer = setTimeout(() => {
        if (gen !== connectionGen) {
          return;
        }
        openSocket();
      }, delay);
    };

    const openSocket = () => {
      if (gen !== connectionGen || typeof WebSocket === "undefined") {
        return;
      }
      void api
        .buildAuthenticatedWsUrl("/api/v1/events")
        .then((wsUrl) => {
          if (gen !== connectionGen) {
            return;
          }
          let sock: WebSocket;
          try {
            sock = new WebSocket(wsUrl);
          } catch {
            set({ wsConnected: false });
            scheduleReconnect();
            return;
          }
          activeWs = sock;

          sock.onopen = () => {
            if (gen !== connectionGen) {
              return;
            }
            currentBackoffMs = MIN_BACKOFF_MS;
            set({ wsConnected: true, error: null });
          };

          sock.onmessage = (msgEv: MessageEvent) => {
            if (gen !== connectionGen || typeof msgEv.data !== "string") {
              return;
            }
            let ev: HubEvent;
            try {
              ev = JSON.parse(msgEv.data) as HubEvent;
            } catch {
              return;
            }

            if (ev.type === "devices.snapshot" && Array.isArray(ev.devices)) {
              set({ devices: snapshotArrayToMap(ev.devices), loading: false });
              return;
            }

            if (ev.type === "device.updated" && ev.device?.serial) {
              const updated = ev.device;
              set((state) => ({
                devices: {
                  ...state.devices,
                  [updated.serial]: updated,
                },
              }));
              return;
            }

            if (ev.type === "device.offline") {
              if (ev.device?.serial) {
                const offlineDev = ev.device;
                set((state) => ({
                  devices: {
                    ...state.devices,
                    [offlineDev.serial]: offlineDev,
                  },
                }));
              } else if (ev.serial) {
                const serial = ev.serial;
                set((state) => {
                  const existing = state.devices[serial];
                  if (!existing) {
                    return state;
                  }
                  return {
                    devices: {
                      ...state.devices,
                      [serial]: {
                        ...existing,
                        state: "OFFLINE",
                        lease: undefined,
                      },
                    },
                  };
                });
              }
            }
          };

          sock.onerror = () => {
            // Handled uniformly in onclose
          };

          sock.onclose = () => {
            if (gen !== connectionGen) {
              return;
            }
            activeWs = null;
            set({ wsConnected: false });
            scheduleReconnect();
          };
        })
        .catch(() => {
          if (gen !== connectionGen) {
            return;
          }
          set({ wsConnected: false });
          scheduleReconnect();
        });
    };

    openSocket();
  },

  disconnect: () => {
    connectionGen++;
    clearReconnectTimer();
    closeActiveWs();
    set({ wsConnected: false });
  },

  renameAlias: async (serial: string, alias: string) => {
    const updated = await api.updateDeviceAlias(serial, alias.trim());
    set((state) => ({
      devices: {
        ...state.devices,
        [updated.serial]: updated,
      },
    }));
    return updated;
  },

  setSearchQuery: (query: string) => set({ searchQuery: query }),

  setStateFilter: (filter: DeviceStateFilter) => set({ stateFilter: filter }),

  setPlatformFilter: (filter: DevicePlatformFilter) =>
    set({ platformFilter: filter }),

  reset: () => {
    get().disconnect();
    set({
      devices: {},
      loading: false,
      error: null,
      wsConnected: false,
      searchQuery: "",
      stateFilter: "ALL",
      platformFilter: "ALL",
    });
  },
}));
