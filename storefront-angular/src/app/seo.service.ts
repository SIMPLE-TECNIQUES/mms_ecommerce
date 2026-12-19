import { DOCUMENT } from '@angular/common';
import { Injectable, effect, inject, signal } from '@angular/core';
import { Meta, Title } from '@angular/platform-browser';
import { NavigationEnd, Router } from '@angular/router';
import { filter } from 'rxjs';
import { CommerceState, Product } from './commerce-state.service';

/**
 * Public site origin used for canonical URLs, Open Graph and JSON-LD. Set it in src/index.html:
 *   <meta name="mms-site-origin" content="https://www.example.com" />
 * Also update the absolute URLs in public/robots.txt, public/sitemap.xml and public/llms.txt.
 */
export let SITE_ORIGIN = 'https://www.vijayelectronicsonline.com';

/** Reads the meta tag from the page (in the browser, or from index.html while prerendering). */
function resolveSiteOrigin(doc: Document): string {
  const configured = doc
    .querySelector<HTMLMetaElement>('meta[name="mms-site-origin"]')
    ?.getAttribute('content')
    ?.trim()
    .replace(/\/+$/, '');
  return configured || 'https://www.vijayelectronicsonline.com';
}

interface RouteSeo {
  title: string;
  description: string;
  path: string;
  keywords: string;
  /** Private or transactional pages are kept out of search and AI indexes. */
  noindex?: boolean;
}

export interface SeoGeoRequirement {
  area: string;
  status: 'ready' | 'needs-hosting' | 'needs-content';
  codeDetail: string;
  productionAction: string;
}

const ROUTE_SEO: RouteSeo[] = [
  {
    path: '/',
    title: 'MMS Computers | Computers, Cameras, Printers and Service',
    description:
      'Shop laptops, cameras, PCs, printers and accessories with local setup, service support, warranties and electronics assistance.',
    keywords:
      'electronics store, laptops, cameras, custom PC, printers, computer service, electronics support',
  },
  {
    path: '/services',
    title: 'Electronics Service Requests | MMS Computers',
    description:
      'Book laptop, PC and camera service requests with customer support details, issue notes and backend ticket tracking.',
    keywords:
      'laptop service, PC service, camera service, electronics repair request, customer support',
  },
  {
    path: '/cart',
    title: 'Cart and Checkout | MMS Computers',
    description:
      'Review selected electronics products and submit an order request through the MMS Computers checkout flow.',
    keywords: 'electronics cart, checkout, order laptops, order cameras, order printers',
    noindex: true,
  },
  {
    path: '/account',
    title: 'My Orders and Service Requests | MMS Computers',
    description: 'Track your MMS Computers orders, payments and service requests.',
    keywords: 'order status, service request status',
    noindex: true,
  },
  {
    path: '/owner', title:'Owner workspace | MMS', description:'Owner apps', keywords:'', noindex:true,
  },
  { path:'/business', title:'Business Tracker | MMS', description:'Monthly goals and sales', keywords:'', noindex:true },
  {
    path: '/admin',
    title: 'Admin Operations | MMS Computers',
    description:
      'Manage products, orders, service tickets and SEO/GEO launch requirements for the online electronics store.',
    keywords: 'admin dashboard, product management, order management, SEO checklist, GEO checklist',
    noindex: true,
  },
];

export const SEO_GEO_REQUIREMENTS: SeoGeoRequirement[] = [
  {
    area: 'robots.txt and AI crawler directives',
    status: 'ready',
    codeDetail:
      'public/robots.txt blocks /cart and /admin for every crawler group (named AI groups repeat the rules) and allows AI search and answer crawlers.',
    productionAction:
      'Decide whether AI training crawlers (GPTBot, ClaudeBot, Google-Extended) stay allowed; AI search visibility is separate.',
  },
  {
    area: 'llms.txt for GEO scanners',
    status: 'ready',
    codeDetail:
      'public/llms.txt summarises the store, categories, services and support modes with links to the public pages.',
    productionAction: 'Add contact details and store location once they are final.',
  },
  {
    area: 'Sitemap discovery',
    status: 'ready',
    codeDetail:
      'public/sitemap.xml lists the static indexable routes (home, services); the API serves /api/sitemap-products.xml with every product page and photo. robots.txt lists both.',
    productionAction:
      'Set PUBLIC_SITE_ORIGIN on the API, then submit both sitemaps in Google Search Console and Bing Webmaster Tools after the production URL is live.',
  },
  {
    area: 'Page metadata, noindex and structured data',
    status: 'ready',
    codeDetail:
      'SeoService sets title, description, canonical and Open Graph per route (including each /products/{id} page), noindex for /cart, /account and /admin, and JSON-LD: Product + Offer per product page, the product catalogue and the service catalogue.',
    productionAction:
      'Check a product URL with Google Rich Results Test after launch. Category landing pages are a possible next step.',
  },
  {
    area: 'Rendering for crawlers',
    status: 'needs-content',
    codeDetail:
      'index.html carries static metadata, store JSON-LD and a noscript summary. Route content is still rendered in the browser.',
    productionAction:
      'Add Angular SSR or prerendering for /, /services and /products/{id} before launch so crawlers that do not run JavaScript see each page.',
  },
  {
    area: 'HTTPS redirect and HSTS',
    status: 'needs-hosting',
    codeDetail:
      'deploy/nginx.conf.example forces http→https; HSTS is prepared but commented out in _headers and nginx. The Go API adds HSTS only over HTTPS.',
    productionAction:
      'Enable the permanent redirect at the host or CDN, verify every page on https, then enable HSTS last.',
  },
  {
    area: 'Security headers',
    status: 'ready',
    codeDetail:
      'public/_headers, the nginx example and the Go API send X-Frame-Options, X-Content-Type-Options, Referrer-Policy and Permissions-Policy.',
    productionAction:
      'Confirm the host applies them (curl -I the live site). Test any future Content-Security-Policy on staging first.',
  },
  {
    area: 'Product images and image sitemap',
    status: 'needs-content',
    codeDetail:
      'Products have a photo URL (Admin > Products). Photos appear on cards and product pages, in Product JSON-LD and og:image, and as image:image entries in /api/sitemap-products.xml. Products without a photo show the CSS icon.',
    productionAction:
      'Upload real product photos (for example to public/assets/products/) and set each product\'s photo URL in Admin.',
  },
  {
    area: 'Social preview image',
    status: 'needs-content',
    codeDetail: 'No share image exists, so the Twitter card is set to "summary" instead of a large image.',
    productionAction: 'Add a 1200×630 share image to public/ and reference it as og:image.',
  },
];

const SERVICE_ROUTE_PATH = '/services';
const PRODUCT_ROUTE_PREFIX = '/products/';

/** Absolute URL for a product photo ('' when the product has none). */
export function productImageUrl(product: Product): string {
  const image = (product.imageUrl || '').trim();
  if (!image) {
    return '';
  }
  return image.startsWith('/') ? `${SITE_ORIGIN}${image}` : image;
}

@Injectable({ providedIn: 'root' })
export class SeoService {
  private readonly router = inject(Router);
  private readonly title = inject(Title);
  private readonly meta = inject(Meta);
  private readonly document = inject(DOCUMENT);
  private readonly store = inject(CommerceState);
  private readonly currentRoute = signal<RouteSeo>(ROUTE_SEO[0]);
  private readonly currentProduct = signal<Product | undefined>(undefined);

  constructor() {
    SITE_ORIGIN = resolveSiteOrigin(this.document);
    // Structured data follows the route, the product being viewed and the live catalogue.
    effect(() =>
      this.syncJsonLd(this.currentRoute(), this.store.products(), this.currentProduct()),
    );
  }

  /**
   * Product detail pages call this once the product has loaded: title, description, canonical,
   * Open Graph image and Product JSON-LD then describe that one product.
   */
  setProduct(product: Product | undefined): void {
    if (!product) {
      this.applyMeta({
        path: this.normalizePath(this.router.url),
        title: 'Product not found | MMS Computers',
        description: 'This product is not available.',
        keywords: '',
        noindex: true,
      });
      this.currentProduct.set(undefined);
      return;
    }

    const category =
      this.store.categories().find((item) => item.id === product.category)?.label ?? product.category;
    const price = new Intl.NumberFormat('en-IN', {
      style: 'currency',
      currency: 'INR',
      maximumFractionDigits: 0,
    }).format(product.price);
    this.applyMeta(
      {
        path: `${PRODUCT_ROUTE_PREFIX}${product.id}`,
        title: `${product.name} | ${category} | MMS Computers`,
        description: `${product.name} at ${price}. ${product.description} Setup and service support from MMS Computers.`.slice(
          0,
          300,
        ),
        keywords: [product.name, category, product.useCase, ...product.specs].join(', '),
      },
      productImageUrl(product),
      'product',
    );
    this.currentProduct.set(product);
  }

  watchRouteChanges(): void {
    this.applyRouteSeo(this.router.url);

    this.router.events.pipe(filter((event): event is NavigationEnd => event instanceof NavigationEnd)).subscribe({
      next: (event) => this.applyRouteSeo(event.urlAfterRedirects),
    });
  }

  private applyRouteSeo(url: string): void {
    const pathname = this.normalizePath(url);
    if (pathname.startsWith(PRODUCT_ROUTE_PREFIX)) {
      // ProductPage fills in the details via setProduct() once the product has loaded.
      if (this.currentProduct()?.id !== pathname.slice(PRODUCT_ROUTE_PREFIX.length)) {
        this.currentProduct.set(undefined);
      }
      return;
    }
    this.currentProduct.set(undefined);
    this.applyMeta(ROUTE_SEO.find((item) => item.path === pathname) ?? ROUTE_SEO[0]);
  }

  private applyMeta(seo: RouteSeo, image = '', type = 'website'): void {
    const canonical = this.canonicalFor(seo);

    this.title.setTitle(seo.title);
    this.meta.updateTag({ name: 'description', content: seo.description });
    this.meta.updateTag({ name: 'keywords', content: seo.keywords });
    this.meta.updateTag({
      name: 'robots',
      content: seo.noindex ? 'noindex, nofollow' : 'index, follow, max-image-preview:large',
    });
    this.meta.updateTag({ property: 'og:title', content: seo.title });
    this.meta.updateTag({ property: 'og:description', content: seo.description });
    this.meta.updateTag({ property: 'og:type', content: type });
    if (image) {
      this.meta.updateTag({ property: 'og:image', content: image });
    } else {
      this.meta.removeTag("property='og:image'");
    }
    this.meta.updateTag({ property: 'og:url', content: canonical });
    this.meta.updateTag({ property: 'og:locale', content: 'en_IN' });
    this.meta.updateTag({ name: 'twitter:card', content: 'summary' });
    this.meta.updateTag({ name: 'twitter:title', content: seo.title });
    this.meta.updateTag({ name: 'twitter:description', content: seo.description });
    this.syncCanonical(canonical);
    this.currentRoute.set(seo);
  }

  private canonicalFor(seo: RouteSeo): string {
    return `${SITE_ORIGIN}${seo.path === '/' ? '/' : seo.path}`;
  }

  private normalizePath(url: string): string {
    const path = url.split('?')[0].split('#')[0] || '/';
    return path.length > 1 && path.endsWith('/') ? path.slice(0, -1) : path;
  }

  private syncCanonical(canonical: string): void {
    let link = this.document.querySelector<HTMLLinkElement>('link[rel="canonical"]');
    if (!link) {
      link = this.document.createElement('link');
      link.rel = 'canonical';
      this.document.head.appendChild(link);
    }
    link.href = canonical;
  }

  private syncJsonLd(seo: RouteSeo, products: Product[], product: Product | undefined): void {
    const id = 'mms-json-ld';
    let script = this.document.getElementById(id) as HTMLScriptElement | null;
    if (!script) {
      script = this.document.createElement('script');
      script.id = id;
      script.type = 'application/ld+json';
      this.document.head.appendChild(script);
    }

    const canonical = this.canonicalFor(seo);
    const storeId = `${SITE_ORIGIN}/#store`;
    const graph: Record<string, unknown>[] = [
      {
        '@type': 'ElectronicsStore',
        '@id': storeId,
        name: 'MMS Computers',
        url: `${SITE_ORIGIN}/`,
        description: ROUTE_SEO[0].description,
        areaServed: { '@type': 'Country', name: 'India' },
        currenciesAccepted: 'INR',
        paymentAccepted: 'UPI, card, pay after confirmation',
        knowsAbout: ['Laptops', 'Cameras', 'Custom PCs', 'Printers', 'Electronics repair and service'],
      },
      {
        '@type': 'WebSite',
        '@id': `${SITE_ORIGIN}/#website`,
        url: `${SITE_ORIGIN}/`,
        name: 'MMS Computers',
        publisher: { '@id': storeId },
        inLanguage: 'en-IN',
      },
      {
        '@type': 'WebPage',
        '@id': `${canonical}#webpage`,
        url: canonical,
        name: seo.title,
        description: seo.description,
        isPartOf: { '@id': `${SITE_ORIGIN}/#website` },
      },
    ];

    if (seo.path === '/' && products.length > 0) {
      graph.push(this.productCatalogue(storeId, products));
    }
    if (seo.path === SERVICE_ROUTE_PATH) {
      graph.push(this.serviceCatalogue(storeId));
    }
    if (product && seo.path === `${PRODUCT_ROUTE_PREFIX}${product.id}`) {
      graph.push({ ...this.productData(product, storeId), '@id': `${canonical}#product`, url: canonical });
      graph.push({
        '@type': 'BreadcrumbList',
        itemListElement: [
          { '@type': 'ListItem', position: 1, name: 'Home', item: `${SITE_ORIGIN}/` },
          { '@type': 'ListItem', position: 2, name: product.name, item: canonical },
        ],
      });
    }

    script.textContent = JSON.stringify({ '@context': 'https://schema.org', '@graph': graph });
  }

  /** Product + Offer data from the live catalogue (prices are whole rupees). */
  private productCatalogue(storeId: string, products: Product[]): Record<string, unknown> {
    const categoryLabel = new Map(this.store.categories().map((category) => [category.id, category.label]));

    return {
      '@type': 'OfferCatalog',
      name: 'MMS Computers products',
      itemListElement: products.map((product, index) => ({
        '@type': 'ListItem',
        position: index + 1,
        item: {
          ...this.productData(product, storeId, categoryLabel),
          url: `${SITE_ORIGIN}${PRODUCT_ROUTE_PREFIX}${product.id}`,
        },
      })),
    };
  }

  /** Product + Offer for one product (prices are whole rupees). */
  private productData(
    product: Product,
    storeId: string,
    categoryLabel = new Map(this.store.categories().map((category) => [category.id, category.label])),
  ): Record<string, unknown> {
    const image = productImageUrl(product);
    return {
      '@type': 'Product',
      sku: product.id,
      name: product.name,
      description: product.description,
      category: categoryLabel.get(product.category) ?? product.category,
      ...(image ? { image } : {}),
      additionalProperty: product.specs.map((spec) => ({
        '@type': 'PropertyValue',
        name: 'Feature',
        value: spec,
      })),
      offers: {
        '@type': 'Offer',
        url: `${SITE_ORIGIN}${PRODUCT_ROUTE_PREFIX}${product.id}`,
        price: product.price,
        priceCurrency: 'INR',
        availability:
          product.stock > 0 ? 'https://schema.org/InStock' : 'https://schema.org/OutOfStock',
        seller: { '@id': storeId },
      },
    };
  }

  private serviceCatalogue(storeId: string): Record<string, unknown> {
    return {
      '@type': 'OfferCatalog',
      name: 'MMS Computers services',
      itemListElement: this.store.serviceGroups.map((group) => ({
        '@type': 'OfferCatalog',
        name: group.title,
        description: group.summary,
        itemListElement: group.services.map((service) => ({
          '@type': 'Offer',
          itemOffered: {
            '@type': 'Service',
            name: service.title,
            description: service.summary,
            serviceType: group.title,
            provider: { '@id': storeId },
            areaServed: { '@type': 'Country', name: 'India' },
          },
        })),
      })),
    };
  }
}
