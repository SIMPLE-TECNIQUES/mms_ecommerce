import { Component, inject, signal, computed, effect, viewChild, ElementRef } from '@angular/core';
import { RouterLink, ActivatedRoute } from '@angular/router';
import { FormsModule } from '@angular/forms';
import { HttpClient } from '@angular/common/http';
import { API_BASE_URL } from './api-config';
import { CommerceState } from './commerce-state.service';
import { AuthService } from './auth.service';

interface Sale {
  productId?: string;
  id: string;
  day: string;
  category: string;
  description: string;
  units: number;
  amount: number;
  rep: string;
  online: boolean;
}
interface Month {
  target: number;
  start: string;
  entries: Sale[];
}
const count = (a: Sale[]) => a.reduce((n, s) => n + s.units, 0);
const cash = (a: Sale[]) => a.reduce((n, s) => n + s.amount, 0);
const pad = (n: number) => String(n).padStart(2, '0');
const indiaDate = () =>
  new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Kolkata' }).format(new Date());

@Component({
  imports: [RouterLink, FormsModule],
  templateUrl: './owner.page.html',
  styleUrl: './owner.page.css',
})
export class OwnerPage {
  readonly tracker = inject(ActivatedRoute).snapshot.data['tracker'] === true;
  readonly store = inject(CommerceState);
  readonly auth = inject(AuthService);
  private http = inject(HttpClient);
  private base = inject(API_BASE_URL) + '/api/admin/business/';
  readonly apps = [
    {
      title: 'Business Tracker',
      path: '/business',
      subtitle: 'Sales & performance',
      text: 'Track sales and service jobs, follow daily trends and see how close you are to your monthly goal.',
    },
    {
      title: 'Admin',
      path: '/admin',
      subtitle: 'Store operations',
      text: 'Manage products and stock, review customer orders and keep service requests moving.',
    },
  ];
  MathRound = Math.round;
  slide = 0;
  touch = 0;
  swipe(x: number) {
    if (Math.abs(x - this.touch) > 48) this.slide = x < this.touch ? 1 : 0;
  }
  readonly tabs = ['Overview', 'Target grid', 'Ledger'];
  readonly categories = [
    'Systems & PCs',
    'Printers & inks',
    'Accessories',
    'Storage & RAM',
    'Repairs',
    'Maintenance',
    'Networking',
    'CCTV',
    'Other',
  ];
  today = signal(indiaDate());
  month = signal(this.today().slice(0, 7));
  data = signal<Month | null>(null);
  status = signal('Loading sales…');
  tab = signal(0);
  channel = signal('');
  channelName(e: Sale) {
    return e.online ? 'Online' : 'In-store';
  }
  channels = computed(() =>
    ['Online', 'In-store'].map((name) => {
      const rows = this.entries().filter((e) => this.channelName(e) === name);
      return {
        name,
        sales: rows.length,
        units: count(rows),
        revenue: cash(rows),
        percent: this.entries().length
          ? Math.round((rows.length / this.entries().length) * 100)
          : 0,
      };
    }),
  );
  filter = signal('');
  query = signal('');
  preview = signal(false);
  busy = signal(false);
  problem = signal('');
  modal = viewChild.required<ElementRef<HTMLDialogElement>>('drawer');
  mode = '';

  goal = 300;
  start = '';
  selected = 0;
  voidRow?: Sale;
  saleKey = '';
  productId = signal('');
  saleDate = signal('');
  product = signal<Sale | null>(null);
  lookupStatus = signal('');
  saleOpen = signal(false);
  reload = signal(0);
  constructor() {
    effect((cleanup) => {
      const open = this.saleOpen(),
        productId = this.productId().trim(),
        day = this.saleDate();
      this.product.set(null);
      this.problem.set('');
      this.lookupStatus.set('');
      if (!open || !productId || !day) return;
      if (!day.startsWith(this.month() + '-') || day > this.today()) {
        this.lookupStatus.set('Choose a date in the selected month, up to today.');
        return;
      }
      this.lookupStatus.set('Looking up product...');
      const headers = this.store.adminHeaders();
      const url = this.base + this.month();
      let sub: { unsubscribe(): void } | undefined;
      const timer = setTimeout(() => {
        sub = this.http.get<Sale>(url, { headers, params: { productId, day } }).subscribe({
          next: (e) => {
            this.product.set(e);
            this.lookupStatus.set('');
          },
          error: (err) =>
            this.lookupStatus.set(
              err.status === 404
                ? 'No active product found for this ID on that date.'
                : 'Could not look up this product. Check your connection and access.',
            ),
        });
      }, 300);
      cleanup(() => {
        clearTimeout(timer);
        sub?.unsubscribe();
      });
    });
    effect((cleanup) => {
      if (!this.tracker) return;
      const month = this.month();
      this.reload();
      this.auth.user();

      this.problem.set('');
      this.data.set(null);
      if (this.preview()) {
        this.data.set(this.sample(month));
        return;
      }
      this.status.set('Loading sales…');
      const sub = this.http
        .get<Month>(this.base + month, { headers: this.store.adminHeaders() })
        .subscribe({
          next: (v) => this.data.set(v),
          error: (e) =>
            this.status.set(
              [401, 403].includes(e.status) ? 'Admin access required' : 'Unable to load sales',
            ),
        });
      cleanup(() => sub.unsubscribe());
    });
  }
  sample(month: string): Month {
    const days =
      month > this.today().slice(0, 7)
        ? 0
        : month === this.today().slice(0, 7)
          ? Number(this.today().slice(-2))
          : this.days();
    const entries = Array.from({ length: days * 2 }, (_, i) => {
      const units = 1 + ((i * 7 + Math.floor(i / 3)) % 9);
      return {
        id: 'example-' + i,
        day: month + '-' + pad(1 + Math.floor(i / 2)),
        description: [
          'Desktop assembly',
          'Ink cartridge',
          'USB hub',
          'SSD upgrade',
          'Board repair',
          'Annual service',
          'Router setup',
          'Camera setup',
          'Adapter',
        ][i % 9],
        category: this.categories[i % 9],
        units,
        amount: units * (300 + (i % 8) * 225),
        rep: 'Demo',
        online: i % 3 === 0,
      };
    }).reverse();
    return { target: 300, start: month + '-01', entries };
  }
  refresh() {
    this.today.set(indiaDate());
    this.reload.update((v) => v + 1);
  }
  days = computed(() =>
    new Date(Number(this.month().slice(0, 4)), Number(this.month().slice(5)), 0).getDate(),
  );
  label = computed(() =>
    new Date(this.month() + '-01T00:00:00').toLocaleDateString('en-IN', {
      month: 'long',
      year: 'numeric',
    }),
  );
  readonly years = Array.from({ length: 101 }, (_, i) => 2000 + i);
  readonly months = Array.from({ length: 12 }, (_, i) =>
    new Date(2020, i, 1).toLocaleString('en-IN', { month: 'short' }),
  );
  pickerYear = Number(this.month().slice(0, 4));
  openCalendar(dialog: HTMLDialogElement) {
    this.pickerYear = Number(this.month().slice(0, 4));
    dialog.showModal();
  }
  monthKey(i: number) {
    return this.pickerYear + '-' + pad(i + 1);
  }
  pickMonth(value: string, dialog: HTMLDialogElement) {
    dialog.close();
    this.month.set(value);
    this.clear();
  }
  openGrid() {
    this.go(1);
    requestAnimationFrame(() => document.getElementById('achievement')?.focus());
  }
  change(delta: number) {
    const d = new Date(this.month() + '-01T00:00:00');
    d.setMonth(d.getMonth() + delta);
    if (d.getFullYear() < 2000 || d.getFullYear() > 2100) return;
    this.month.set(d.getFullYear() + '-' + pad(d.getMonth() + 1));
    this.clear();
  }
  clear() {
    this.query.set('');
    this.filter.set('');
    this.channel.set('');
    this.selected = 0;
  }
  go(i: number) {
    this.clear();
    this.tab.set(i);
  }
  entries = computed(() =>
    (this.data()?.entries ?? []).map((e) =>
      e.online && e.category === 'Storefront' ? { ...e, category: 'Online orders' } : e,
    ),
  );
  active = computed(() => this.entries().filter((e) => e.day >= this.data()!.start));
  total = computed(() => count(this.active()));
  revenue = computed(() => cash(this.entries()));
  goalLeft = computed(() => Math.max(0, (this.data()?.target ?? 300) - this.total()));
  percent = computed(() => Math.round((this.total() * 1000) / (this.data()?.target ?? 300)) / 10);
  remaining = computed(() => {
    const from = this.today() > this.data()!.start ? this.today() : this.data()!.start;
    return from.startsWith(this.month()) ? this.days() - Number(from.slice(-2)) + 1 : 0;
  });
  pace = computed(() => Math.ceil(this.goalLeft() / Math.max(1, this.remaining())));
  chart = computed(() =>
    Array.from({ length: this.days() }, (_, i) => {
      const day = this.month() + '-' + pad(i + 1);
      const rows = this.entries().filter((e) => e.day === day);
      return { day, units: count(rows), amount: cash(rows) };
    }),
  );
  peak = computed(() => Math.max(1, ...this.chart().map((x) => x.units)));
  mix = computed(() =>
    [...new Set(this.entries().map((e) => e.category))]
      .map((name) => ({ name, units: count(this.entries().filter((e) => e.category === name)) }))
      .sort((a, b) => b.units - a.units),
  );
  grossUnits = computed(() => count(this.entries()));
  grid = computed(() => Array.from({ length: this.data()?.target ?? 0 }, (_, i) => i + 1));
  filtered = computed(() =>
    this.entries().filter(
      (e) =>
        (!this.channel() || this.channel() === this.channelName(e)) &&
        (!this.filter() || this.filter() === e.category) &&
        [e.productId ?? '', e.description, e.rep, e.day, e.category]
          .join(' ')
          .toLowerCase()
          .includes(this.query().trim().toLowerCase()),
    ),
  );
  money(n: number) {
    return '₹' + n.toLocaleString('en-IN');
  }
  open(mode: string, row?: Sale) {
    this.problem.set('');
    this.mode = mode;
    this.goal = this.data()?.target ?? 300;
    this.start = this.data()?.start ?? this.month() + '-01';
    this.voidRow = row;
    if (mode === 'Log sale') {
      this.today.set(indiaDate());
      this.productId.set('');
      this.saleDate.set(
        this.today().startsWith(this.month()) ? this.today() : this.month() + '-01',
      );
      this.saleKey = crypto.randomUUID();
      this.saleOpen.set(true);
    }
    this.modal().nativeElement.showModal();
  }
  save() {
    if (this.busy()) return;
    const dialog = this.modal().nativeElement;
    if (this.preview()) return;
    const productId = this.productId().trim(),
      day = this.saleDate();
    if (
      this.mode === 'Log sale' &&
      (this.product()?.productId !== productId || this.product()?.day !== day)
    )
      return;
    const [method, path, body] =
      this.mode === 'Monthly goal'
        ? (['PUT', '', { target: this.goal, start: this.start }] as const)
        : this.mode === 'Void entry'
          ? (['DELETE', '/' + this.voidRow!.id, null] as const)
          : (['POST', '', { productId, day }] as const);
    this.busy.set(true);
    this.http
      .request(method, this.base + this.month() + path, {
        headers:
          method === 'POST'
            ? this.store.adminHeaders().set('Idempotency-Key', this.saleKey)
            : this.store.adminHeaders(),
        body,
      })
      .subscribe({
        next: () => {
          this.busy.set(false);
          dialog.close();
          this.clear();
          this.refresh();
        },
        error: () => {
          this.busy.set(false);
          this.problem.set('Could not save. Check the details and your access, then retry.');
        },
      });
  }
  export() {
    const cell = (v: unknown) => {
      let s = String(v);
      if (/^[\s]*[=+@-]/.test(s)) s = "'" + s;
      return '"' + s.replaceAll('"', '""') + '"';
    };
    const rows = [
      [
        'Date',
        'Sales channel',
        'Product ID',
        'Category',
        'Description',
        'Representative',
        'Units',
        'INR',
      ],
      ...this.filtered().map((e) => [
        e.day,
        this.channelName(e),
        e.productId ?? '',
        e.category,
        e.description,
        e.rep,
        e.units,
        e.amount,
      ]),
    ];
    const a = document.createElement('a');
    a.href = URL.createObjectURL(
      new Blob(['\ufeff' + rows.map((r) => r.map(cell).join(',')).join('\r\n')], {
        type: 'text/csv;charset=utf-8',
      }),
    );
    a.download = 'MMS-' + this.month() + '.csv';
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }
}
