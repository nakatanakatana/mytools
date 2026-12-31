import { formatLocalTime } from '../utils/time';

export function LocalTime(props: { value?: string | null; style?: 'short' | 'full' }) {
  return (
    <time datetime={props.value ?? undefined}>
      {formatLocalTime(props.value, props.style ?? 'full')}
    </time>
  );
}
