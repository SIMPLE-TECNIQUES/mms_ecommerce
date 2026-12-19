package database

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Seed inserts the storefront categories and, when demoProducts is true, the six sample
// products. Existing rows are never overwritten, so restarting the API no longer resets stock,
// prices or edits made through the admin screen.
func Seed(ctx context.Context, pool *pgxpool.Pool, demoProducts bool) error {
	batch := []string{
		`insert into categories (id, label, description) values
			('cameras', 'Camera', 'Creator kits, CCTV, lenses'),
			('laptops', 'Laptop', 'Student, business, gaming'),
			('pcs', 'PC', 'Custom builds and workstations'),
			('printers', 'Printer', 'Home, office, consumables'),
			('accessories', 'Accessories', 'Docks, UPS, power, cables'),
			('phones', 'Smartphones', 'Mobile phones and smartphones')
		on conflict (id) do nothing`,
		`insert into products (id, name, category_id, use_case, price, stock_quantity, icon, badge, description, specs, services) values
			('lap-student-pro', 'Student Performance Laptop', 'laptops', 'Students and families', 48990, 8, 'laptop', 'Setup ready', 'Balanced notebook for classes, online exams, documents, and home use.', array['16GB RAM', '512GB SSD', 'Warranty', 'Bag bundle'], array['OS setup', 'Data migration', 'Warranty reminder']),
			('cam-creator-kit', 'Creator Mirrorless Kit', 'cameras', 'Creators and photographers', 82990, 5, 'camera', 'Kit bundle', 'Camera body, starter lens, memory, tripod, and cleaning essentials.', array['4K video', 'Lens check', '64GB card', 'Tripod'], array['Buying consultation', 'Firmware update', 'Lens cleaning']),
			('pc-gaming-build', 'Gaming PC Build', 'pcs', 'Gamers and PC builders', 118500, 3, 'desktop', 'Compatibility', 'Custom build package with thermal planning, assembly, and burn-in report.', array['RTX GPU', '1TB NVMe', '650W PSU', 'Benchmarked'], array['Assembly', 'BIOS setup', 'Burn-in report']),
			('print-office-tank', 'Office Ink Tank Printer', 'printers', 'Home and small office', 18990, 10, 'printer', 'Installable', 'Multifunction printer with driver setup, Wi-Fi configuration, and test print.', array['Wi-Fi', 'Scanner', 'Low cost/page', 'GST invoice'], array['Installation', 'Driver setup', 'AMC option']),
			('dock-business-usbc', 'USB-C Work Desk Dock', 'accessories', 'Professionals and SMEs', 8990, 14, 'plug', 'Validated', 'Desk dock for monitors, keyboard, mouse, charging, and network expansion.', array['HDMI', 'LAN', 'PD charging', 'Compatibility review'], array['Compatibility validation']),
			('ups-printer-pc', 'Power Protection Bundle', 'accessories', 'Homes, clinics, and offices', 12990, 6, 'battery', 'Bundle', 'UPS, surge protection, and cable kit sized for PC or printer workflows.', array['UPS', 'Surge guard', 'Cables', 'Load sizing'], array['Power sizing', 'Onsite setup'])
		on conflict (id) do nothing`,
	}

	if !demoProducts {
		batch = batch[:1]
	}

	for _, query := range batch {
		if _, err := pool.Exec(ctx, query); err != nil {
			return err
		}
	}

	return nil
}
