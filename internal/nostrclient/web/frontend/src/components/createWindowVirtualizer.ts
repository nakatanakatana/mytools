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

export interface WindowVirtualizerParams<TKey extends string | number = number> {
  count: () => number;
  estimateSize: (index: number) => number;
  overscan?: number;
  scrollMargin?: () => number;
  scrollPaddingStart?: () => number;
  getItemKey?: (index: number) => TKey;
  initialOffset?: number | (() => number);
  initialMeasurementsCache?: VirtualItem<TKey>[];
}

export interface WindowVirtualizerHandle<TKey extends string | number = number> {
  getVirtualItems: () => VirtualItem<TKey>[];
  getTotalSize: () => number;
  getScrollMargin: () => number;
  measureElement: (el: Element | null | undefined) => void;
  scrollToIndex: (index: number, options?: { align?: 'start' | 'center' | 'end' | 'auto' }) => void;
  scrollToOffset: (offset: number) => void;
  takeSnapshot: () => VirtualItem<TKey>[];
}

export function createWindowVirtualizer<TKey extends string | number = number>(
  params: WindowVirtualizerParams<TKey>,
): WindowVirtualizerHandle<TKey> {
  const [virtualItems, setVirtualItems] = createSignal<VirtualItem<TKey>[]>([]);
  const [totalSize, setTotalSize] = createSignal(0);

  const buildOptions = (
    count: number,
    scrollMargin: number,
    scrollPaddingStart: number,
  ): VirtualizerOptions<Window, Element, TKey> => ({
    count,
    getScrollElement: () => (typeof window !== 'undefined' ? window : null),
    estimateSize: params.estimateSize,
    overscan: params.overscan ?? 5,
    scrollMargin,
    scrollPaddingStart,
    getItemKey: params.getItemKey,
    observeElementRect: observeWindowRect,
    observeElementOffset: observeWindowOffset,
    scrollToFn: windowScroll,
    initialOffset:
      params.initialOffset ?? (() => (typeof window !== 'undefined' ? window.scrollY : 0)),
    initialMeasurementsCache: params.initialMeasurementsCache,
    measureElement:
      typeof window !== 'undefined' && navigator.userAgent.indexOf('Firefox') === -1
        ? measureElement
        : undefined,
    onChange: (inst) => {
      setVirtualItems(inst.getVirtualItems());
      setTotalSize(inst.getTotalSize());
    },
  });

  const instance = new Virtualizer<Window, Element, TKey>(
    buildOptions(params.count(), 0, 0),
  );

  onSettled(() => {
    instance.setOptions(
      buildOptions(
        params.count(),
        params.scrollMargin?.() ?? 0,
        params.scrollPaddingStart?.() ?? 0,
      ),
    );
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
      scrollPaddingStart: params.scrollPaddingStart?.() ?? 0,
    }),
    ({ count, scrollMargin, scrollPaddingStart }) => {
      instance.setOptions(buildOptions(count, scrollMargin, scrollPaddingStart));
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
    scrollToOffset: (offset) => {
      instance.scrollToOffset(offset);
    },
    takeSnapshot: () => instance.takeSnapshot(),
  };
}
