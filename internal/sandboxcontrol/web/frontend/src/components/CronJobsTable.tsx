import { For, Show } from 'solid-js';
import type { CronJobInfo } from '../types';
import { LocalTime } from './LocalTime';

interface CronJobsTableProps {
  cronJobs: CronJobInfo[];
  timeStyle?: 'short' | 'full';
  busyCronJob: string | null;
  onTrigger: (name: string) => void;
}

export function CronJobsTable(props: CronJobsTableProps) {
  return (
    <Show when={props.cronJobs.length > 0}>
      <h2>
        Scheduled Jobs (<code>CronJob</code>)
      </h2>
      <div class="table-wrapper" tabindex={0} role="region" aria-label="Scheduled Jobs">
        <table>
          <thead>
            <tr>
              <th>CronJob</th>
              <th>Schedule</th>
              <th>Status</th>
              <th>Last Scheduled</th>
              <th>Action</th>
            </tr>
          </thead>
          <tbody>
            <For each={props.cronJobs}>
              {(cj) => (
                <tr>
                  <td data-label="CronJob">
                    <code>{cj.name}</code>
                  </td>
                  <td data-label="Schedule">
                    <code>{cj.schedule}</code>
                    <Show when={cj.time_zone}>
                      {' '}
                      <span class="muted">({cj.time_zone})</span>
                    </Show>
                  </td>
                  <td data-label="Status">
                    <Show
                      when={!cj.suspend}
                      fallback={<span class="badge warning">suspended</span>}
                    >
                      <Show
                        when={cj.active_count > 0}
                        fallback={<span class="badge completed">active</span>}
                      >
                        <span class="badge running">running ({cj.active_count})</span>
                      </Show>
                    </Show>
                  </td>
                  <td data-label="Last Scheduled" class="muted">
                    <Show when={cj.last_schedule_time} fallback="-">
                      <LocalTime value={cj.last_schedule_time} style={props.timeStyle ?? 'short'} />
                    </Show>
                  </td>
                  <td data-label="Action">
                    <button
                      type="button"
                      class="primary"
                      disabled={props.busyCronJob === cj.name}
                      onClick={() => props.onTrigger(cj.name)}
                    >
                      {props.busyCronJob === cj.name ? 'Triggering...' : 'Run Now'}
                    </button>
                  </td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </div>
    </Show>
  );
}
