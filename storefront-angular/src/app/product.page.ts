import { CurrencyPipe } from '@angular/common';
import { Component, OnDestroy, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';
import { CommerceState, Product } from './commerce-state.service';
import { ProductCartControl } from './product-cart-control';
import { ProductShare } from './product-share';
import { SeoService } from './seo.service';

/** Product detail page: /products/:id. Each product gets its own indexable URL. */
@Component({
  imports: [CurrencyPipe, RouterLink, ProductCartControl, ProductShare],
  templateUrl: './product.page.html',
  styleUrl: './product.page.css',
})
export class ProductPage implements OnDestroy {
  readonly store = inject(CommerceState);
  private readonly seo = inject(SeoService);
  private readonly route = inject(ActivatedRoute);

  readonly productId = signal('');
  readonly fetched = signal<Product | undefined>(undefined);
  readonly loading = signal(true);
  readonly notFound = signal(false);
  readonly imageFailed = signal(false);

  /** Live API data wins; the loaded catalogue (or offline fallback) shows instantly. */
  readonly product = computed(
    () => this.fetched() ?? this.store.products().find((item) => item.id === this.productId()),
  );

  readonly categoryLabel = computed(() => {
    const product = this.product();
    return (
      this.store.categories().find((category) => category.id === product?.category)?.label ?? ''
    );
  });

  readonly related = computed(() => {
    const product = this.product();
    if (!product) {
      return [];
    }
    return this.store
      .products()
      .filter((item) => item.category === product.category && item.id !== product.id)
      .slice(0, 3);
  });

  readonly serviceGroup = computed(() =>
    this.store.serviceGroups.find((group) => group.category === this.product()?.category),
  );

  private readonly subscriptions = new Subscription();

  constructor() {
    this.subscriptions.add(
      this.route.paramMap.subscribe((params) => this.load(params.get('id') || '')),
    );
  }

  ngOnDestroy(): void {
    this.subscriptions.unsubscribe();
  }

  private load(id: string): void {
    this.productId.set(id);
    this.fetched.set(undefined);
    this.notFound.set(false);
    this.imageFailed.set(false);
    this.loading.set(true);

    const known = this.store.products().find((item) => item.id === id);
    if (known) {
      this.seo.setProduct(known);
    }

    this.subscriptions.add(
      this.store.productById(id).subscribe({
        next: (product) => {
          this.fetched.set(product);
          this.loading.set(false);
          this.seo.setProduct(product);
        },
        error: (error: { status?: number }) => {
          this.loading.set(false);
          if (error.status === 404) {
            this.notFound.set(true);
            this.seo.setProduct(undefined);
          } else if (!known) {
            // API unreachable and not in the offline catalogue.
            this.notFound.set(true);
            this.seo.setProduct(undefined);
          }
        },
      }),
    );
  }
}
