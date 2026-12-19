import { CurrencyPipe, DatePipe } from '@angular/common';
import {
  Component,
  DestroyRef,
  OnInit,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Subscription } from 'rxjs';
import { describeApiError } from './api-config';
import { CommerceState, MonthlyInventory } from './commerce-state.service';

@Component({
  selector: 'mms-admin-inventory-report',
  imports: [CurrencyPipe, DatePipe],
  templateUrl: './admin-inventory-report.html',
})
export class AdminInventoryReport implements OnInit {
  private readonly store = inject(CommerceState);
  private readonly destroyRef = inject(DestroyRef);
  private request?: Subscription;

  readonly section = input.required<'sales' | 'stock'>();
  readonly sectionChange = output<'sales' | 'stock'>();
  readonly currentMonth = new Date(Date.now() + (5 * 60 + 30) * 60_000).toISOString().slice(0, 7);
  readonly month = signal(this.currentMonth);
  readonly report = signal<MonthlyInventory | null>(null);
  readonly loading = signal(false);
  readonly error = signal('');
  readonly categoryLabels = computed(
    () =>
      new Map<string, string>(
        this.store.categories().map((category) => [category.id, category.label]),
      ),
  );
  readonly saleTotals = computed(() => {
    const totals = new Map<string, { id: string; name: string; quantity: number; gross: number }>();
    for (const line of this.report()?.sales ?? []) {
      const total = totals.get(line.productId) ?? {
        id: line.productId,
        name: line.productName,
        quantity: 0,
        gross: 0,
      };
      total.quantity += line.quantity;
      total.gross += line.quantity * line.unitPrice;
      totals.set(line.productId, total);
    }
    return [...totals.values()].sort(
      (a, b) => b.quantity - a.quantity || a.name.localeCompare(b.name),
    );
  });

  ngOnInit(): void {
    this.load(this.month());
  }

  load(month: string): void {
    if (!month || month > this.currentMonth) return;
    this.request?.unsubscribe();
    this.month.set(month);
    this.report.set(null);
    this.error.set('');
    this.loading.set(true);
    this.request = this.store
      .monthlyInventory(month)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (report) => {
          this.report.set(report);
          this.loading.set(false);
        },
        error: (error: unknown) => {
          this.error.set(describeApiError(error, 'load the monthly inventory report'));
          this.loading.set(false);
        },
      });
  }
}
