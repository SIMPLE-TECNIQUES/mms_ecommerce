import { Component, ElementRef, computed, inject, input, signal } from '@angular/core';
import type { Product } from './commerce-state.service';

@Component({
  selector: 'mms-product-share',
  templateUrl: './product-share.html',
  styleUrl: './product-share.css',
  host: {
    '(document:click)': 'dismissOutside($event)',
    '(focusout)': 'dismissOutside($event, true)',
  },
})
export class ProductShare {
  readonly product = input.required<Product>();
  private readonly host = inject(ElementRef<HTMLElement>);
  readonly url = signal('');
  readonly copyState = signal<'idle' | 'copied' | 'manual'>('idle');

  readonly instagram = signal(false);
  readonly links = computed(() => {
    const product = this.product();
    const url = encodeURIComponent(this.url());
    const name = encodeURIComponent(product.name);
    const media =
      product.imageUrl && this.url()
        ? '&media=' + encodeURIComponent(new URL(product.imageUrl, this.url()).href)
        : '';
    return {
      email: 'mailto:?subject=' + name + '&body=' + url,
      whatsapp:
        (/Android|iPhone|iPad|iPod/i.test(navigator.userAgent)
          ? 'https://wa.me/?text='
          : 'https://web.whatsapp.com/send?text=') +
        encodeURIComponent(
          [
            product.name,
            '₹' + product.price.toLocaleString('en-IN'),
            product.description,
            '\n' + this.whatsappUrl(),
          ]
            .filter(Boolean)
            .join('\n'),
        ),
      pinterest:
        'https://www.pinterest.com/pin/create/button/?url=' + url + '&description=' + name + media,
      facebook: 'https://www.facebook.com/sharer/sharer.php?u=' + url,
      x: 'https://twitter.com/intent/tweet?text=' + name + '&url=' + url,
    };
  });

  toggle(): void {
    this.instagram.set(false);
    this.copyState.set('idle');
    this.url.set(this.url() ? '' : window.location.origin + window.location.pathname);
  }

  private whatsappUrl(): string {
    const page = new URL(this.url());
    const publicOrigin = document
      .querySelector<HTMLMetaElement>('meta[name="mms-share-origin"]')
      ?.content.trim();
    if (publicOrigin && URL.canParse(publicOrigin)) {
      const site = new URL(publicOrigin);
      if (site.protocol === 'https:') return site.origin + page.pathname;
    }
    // Local test links only work on the computer running MMS.
    if (page.hostname === 'localhost') page.hostname = '127.0.0.1';
    return page.href;
  }
  dismissOutside(event: Event, focus = false): void {
    const target = focus ? (event as FocusEvent).relatedTarget : event.target;
    if (this.url() && target instanceof Node && !this.host.nativeElement.contains(target)) {
      this.url.set('');
    }
  }

  async copy(forInstagram = false): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.url());
      this.copyState.set('copied');
    } catch {
      this.copyState.set('manual');
    } finally {
      this.instagram.set(forInstagram);
    }
  }
}

