import {
  measureElement,
  observeWindowOffset,
  observeWindowRect,
  Virtualizer,
  windowScroll,
  type VirtualItem,
  type VirtualizerOptions,
} from '@tanstack/virtual-core';
import { createEffect, createSignal, onSettled } from 'solid-js';

export interface WindowVirtualizerParams {
  count: () => number;
  estimateSize: (index: number) => number;
  overscan?: number;
  scrollMargin?: () => number;
}

export interface WindowVirtualizerHandle {
  getVirtualItems: () => VirtualItem[];
  getTotalSize: () => number;
  getScrollMargin: () => number;
  measureElement: (el: Element | null | undefined) => void;
  scrollToIndex: (index: number, options?: { align?: 'start' | 'center' | 'end' | 'auto' }) => void;
}

export function createWindowVirtualizer(params: WindowVirtualizerParams): WindowVirtualizerHandle {
  const [virtualItems, setVirtualItems] = createSignal<VirtualItem[]>([]);
  const [totalSize, setTotalSize] = createSignal(0);

  const buildOptions = (
    count: number,
    scrollMargin: number,
  ): VirtualizerOptions<Window, Element> => ({
    count,
    getScrollElement: () => (typeof window !== 'undefined' ? window : null),
    estimateSize: params.estimateSize,
    overscan: params.overscan ?? 5,
    scrollMargin,
    observeElementRect: observeWindowRect,
    observeElementOffset: observeWindowOffset,
    scrollToFn: windowScroll,
    initialOffset: () => (typeof window !== 'undefined' ? window.scrollY : 0),
    measureElement:
      typeof window !== 'undefined' && navigator.userAgent.indexOf('Firefox') === -1
        ? measureElement
        : undefined,
    onChange: (inst) => {
      setVirtualItems(inst.getVirtualItems());
      setTotalSize(inst.getTotalSize());
    },
  });

  const instance = new Virtualizer<Window, Element>(
    buildOptions(0, 0),
  );

  onSettled(() => {
    const cleanup = instance._didMount();
    instance._willUpdate();
    setVirtualItems(instance.getVirtualItems());
    setTotalSize(instance.getTotalSize());
    return () => {
      cleanup();
    };
  });

  createEffect(
    () => ({
      count: params.count(),
      scrollMargin: params.scrollMargin?.() ?? 0,
    }),
    ({ count, scrollMargin }) => {
      instance.setOptions(buildOptions(count, scrollMargin));
      instance._willUpdate();
      setVirtualItems(instance.getVirtualItems());
      setTotalSize(instance.getTotalSize());
    },
  );

  return {
    getVirtualItems: () => virtualItems(),
    getTotalSize: () => totalSize(),
    getScrollMargin: () => instance.options.scrollMargin,
    measureElement: (el) => {
      if (el) instance.measureElement(el);
    },
    scrollToIndex: (index, options) => {
      instance.scrollToIndex(index, options);
    },
  };
}
