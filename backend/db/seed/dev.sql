-- Development seed data: NOT a migration. Safe to run more than once (fixed ids,
-- existing rows are left alone). Apply with the command in the README.
--
-- The seed admin is DISABLED and has no usable password; create a real superadmin
-- with `server create-superadmin` (see README, "Admin auth").

SET NAMES utf8mb4;
START TRANSACTION;

INSERT INTO admin_users (id, username, email, password_hash, role, status) VALUES
  ('a0000000-0000-4000-8000-000000000001', 'seed', 'seed@example.invalid', '!', 'SUPERADMIN', 'DISABLED')
ON DUPLICATE KEY UPDATE id = id;

INSERT INTO product_types (id, name, slug, description) VALUES
  ('b0000000-0000-4000-8000-000000000001', '3D Model', '3d-model', 'Meshes and scenes (FBX, OBJ, glTF, Blend).'),
  ('b0000000-0000-4000-8000-000000000002', 'Audio',    'audio',    'Music loops and sound effects.'),
  ('b0000000-0000-4000-8000-000000000003', 'Image',    'image',    'Textures, illustrations and photos.'),
  ('b0000000-0000-4000-8000-000000000004', 'Archive',  'archive',  'Bundles of mixed assets.'),
  ('b0000000-0000-4000-8000-000000000005', 'Document', 'document', 'Guides and templates (PDF).')
ON DUPLICATE KEY UPDATE id = id;

-- "Game assets" has two children; "Retired" is inactive and must not show up.
INSERT INTO categories (id, parent_id, name, slug, sort_order, is_active) VALUES
  ('c0000000-0000-4000-8000-000000000001', NULL, 'Game assets', 'game-assets', 0, 1),
  ('c0000000-0000-4000-8000-000000000002', 'c0000000-0000-4000-8000-000000000001', 'Environments', 'environments', 0, 1),
  ('c0000000-0000-4000-8000-000000000003', 'c0000000-0000-4000-8000-000000000001', 'Characters', 'characters', 1, 1),
  ('c0000000-0000-4000-8000-000000000004', NULL, 'Music & sound', 'music-sound', 1, 1),
  ('c0000000-0000-4000-8000-000000000005', NULL, 'Learning', 'learning', 2, 1),
  ('c0000000-0000-4000-8000-000000000006', NULL, 'Retired', 'retired', 3, 0)
ON DUPLICATE KEY UPDATE id = id;

INSERT INTO tags (id, name, slug) VALUES
  ('d0000000-0000-4000-8000-000000000001', 'Low poly',  'low-poly'),
  ('d0000000-0000-4000-8000-000000000002', 'Nature',    'nature'),
  ('d0000000-0000-4000-8000-000000000003', 'Sci-fi',    'sci-fi'),
  ('d0000000-0000-4000-8000-000000000004', 'Loop',      'loop'),
  ('d0000000-0000-4000-8000-000000000005', 'PBR',       'pbr'),
  ('d0000000-0000-4000-8000-000000000006', 'Beginner',  'beginner')
ON DUPLICATE KEY UPDATE id = id;

-- 8 published products + 1 draft (the draft must 404 on the storefront).
INSERT INTO products (id, product_type_id, sku, name, slug, short_description, description,
                      price_minor, currency, status, created_by, published_at) VALUES
  ('e0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000001', 'MDL-TREE-01',
   'Low-poly Tree Pack', 'low-poly-tree-pack', '24 stylized trees for mobile and web games.',
   'Pines, oaks and birches in three seasons. Under 500 triangles each. FBX, OBJ and glTF.',
   1200, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-01 10:00:00'),
  ('e0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000001', 'MDL-SHIP-01',
   'Sci-fi Cargo Ship', 'sci-fi-cargo-ship', 'A rigged freighter with interior and PBR textures.',
   'Game-ready hero asset: 18k triangles, 4K PBR texture set, separate doors and landing gear.',
   3900, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-05 10:00:00'),
  ('e0000000-0000-4000-8000-000000000003', 'b0000000-0000-4000-8000-000000000001', 'MDL-KNIGHT-01',
   'Low-poly Knight', 'low-poly-knight', 'Rigged character with 12 animations.',
   'Idle, walk, run, attack and more. Humanoid rig, one 1K texture atlas.',
   1900, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-12 10:00:00'),
  ('e0000000-0000-4000-8000-000000000004', 'b0000000-0000-4000-8000-000000000002', 'AUD-FOREST-01',
   'Ambient Forest Loop', 'ambient-forest-loop', 'Birds, wind and leaves: a seamless 3-minute loop.',
   'Recorded in a beech forest at dawn. 48 kHz / 24-bit WAV plus OGG.',
   500, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-03 10:00:00'),
  ('e0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000002', 'AUD-SYNTH-01',
   'Synthwave Battle Theme', 'synthwave-battle-theme', 'Driving retro synth track with loop points.',
   'Full track, 60-second loop and stems. Royalty-free for games and video.',
   900, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-20 10:00:00'),
  ('e0000000-0000-4000-8000-000000000006', 'b0000000-0000-4000-8000-000000000003', 'IMG-MOSS-01',
   'Mossy Stone Textures', 'mossy-stone-textures', 'Ten tileable PBR stone textures.',
   'Albedo, normal, roughness and height maps at 2K and 4K.',
   700, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-08 10:00:00'),
  ('e0000000-0000-4000-8000-000000000007', 'b0000000-0000-4000-8000-000000000004', 'ARC-STARTER-01',
   'Forest Starter Bundle', 'forest-starter-bundle', 'Trees, textures and ambience in one archive.',
   'Everything you need for a small forest scene. Includes the tree pack, stone textures and forest loop.',
   1800, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-25 10:00:00'),
  ('e0000000-0000-4000-8000-000000000008', 'b0000000-0000-4000-8000-000000000005', 'DOC-GUIDE-01',
   'Blender Low-poly Guide', 'blender-low-poly-guide', 'A 60-page PDF on modelling low-poly props.',
   'From blocking out to UV unwrapping and export settings for game engines.',
   300, 'USD', 'PUBLISHED', 'a0000000-0000-4000-8000-000000000001', '2026-11-15 10:00:00'),
  ('e0000000-0000-4000-8000-000000000009', 'b0000000-0000-4000-8000-000000000001', 'MDL-DRAGON-01',
   'Dragon (work in progress)', 'dragon-wip', 'Not released yet.',
   'Draft product: never visible on the storefront.',
   4900, 'USD', 'DRAFT', 'a0000000-0000-4000-8000-000000000001', NULL)
ON DUPLICATE KEY UPDATE id = id;

-- Stock: the knight is sold out; the ship has copies reserved and sold.
INSERT INTO product_inventory (id, product_id, stock_total, stock_reserved, stock_sold) VALUES
  ('f0000000-0000-4000-8000-000000000001', 'e0000000-0000-4000-8000-000000000001', 25, 0, 3),
  ('f0000000-0000-4000-8000-000000000002', 'e0000000-0000-4000-8000-000000000002', 10, 2, 5),
  ('f0000000-0000-4000-8000-000000000003', 'e0000000-0000-4000-8000-000000000003', 5, 0, 5),
  ('f0000000-0000-4000-8000-000000000004', 'e0000000-0000-4000-8000-000000000004', 50, 0, 0),
  ('f0000000-0000-4000-8000-000000000005', 'e0000000-0000-4000-8000-000000000005', 20, 1, 4),
  ('f0000000-0000-4000-8000-000000000006', 'e0000000-0000-4000-8000-000000000006', 40, 0, 12),
  ('f0000000-0000-4000-8000-000000000007', 'e0000000-0000-4000-8000-000000000007', 15, 0, 0),
  ('f0000000-0000-4000-8000-000000000008', 'e0000000-0000-4000-8000-000000000008', 100, 0, 30),
  ('f0000000-0000-4000-8000-000000000009', 'e0000000-0000-4000-8000-000000000009', 3, 0, 0)
ON DUPLICATE KEY UPDATE id = id;

INSERT INTO product_categories (product_id, category_id) VALUES
  ('e0000000-0000-4000-8000-000000000001', 'c0000000-0000-4000-8000-000000000001'),
  ('e0000000-0000-4000-8000-000000000001', 'c0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000002', 'c0000000-0000-4000-8000-000000000001'),
  ('e0000000-0000-4000-8000-000000000003', 'c0000000-0000-4000-8000-000000000001'),
  ('e0000000-0000-4000-8000-000000000003', 'c0000000-0000-4000-8000-000000000003'),
  ('e0000000-0000-4000-8000-000000000004', 'c0000000-0000-4000-8000-000000000004'),
  ('e0000000-0000-4000-8000-000000000005', 'c0000000-0000-4000-8000-000000000004'),
  ('e0000000-0000-4000-8000-000000000006', 'c0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000007', 'c0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000008', 'c0000000-0000-4000-8000-000000000005'),
  ('e0000000-0000-4000-8000-000000000008', 'c0000000-0000-4000-8000-000000000006')
ON DUPLICATE KEY UPDATE product_id = product_id;

INSERT INTO product_tags (product_id, tag_id) VALUES
  ('e0000000-0000-4000-8000-000000000001', 'd0000000-0000-4000-8000-000000000001'),
  ('e0000000-0000-4000-8000-000000000001', 'd0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000002', 'd0000000-0000-4000-8000-000000000003'),
  ('e0000000-0000-4000-8000-000000000002', 'd0000000-0000-4000-8000-000000000005'),
  ('e0000000-0000-4000-8000-000000000003', 'd0000000-0000-4000-8000-000000000001'),
  ('e0000000-0000-4000-8000-000000000004', 'd0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000004', 'd0000000-0000-4000-8000-000000000004'),
  ('e0000000-0000-4000-8000-000000000005', 'd0000000-0000-4000-8000-000000000004'),
  ('e0000000-0000-4000-8000-000000000006', 'd0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000006', 'd0000000-0000-4000-8000-000000000005'),
  ('e0000000-0000-4000-8000-000000000007', 'd0000000-0000-4000-8000-000000000002'),
  ('e0000000-0000-4000-8000-000000000008', 'd0000000-0000-4000-8000-000000000001'),
  ('e0000000-0000-4000-8000-000000000008', 'd0000000-0000-4000-8000-000000000006')
ON DUPLICATE KEY UPDATE product_id = product_id;

-- Preview images (metadata only; the files arrive with uploads in milestone 3).
INSERT INTO product_media (id, product_id, original_filename, storage_key, mime_type, file_size,
                           width, height, alt_text, is_primary, sort_order) VALUES
  ('90000000-0000-4000-8000-000000000001', 'e0000000-0000-4000-8000-000000000001', 'trees.png',
   'seed/media/low-poly-tree-pack.png', 'image/png', 204800, 1600, 900, 'Low-poly trees in a meadow', 1, 0),
  ('90000000-0000-4000-8000-000000000002', 'e0000000-0000-4000-8000-000000000001', 'trees-winter.png',
   'seed/media/low-poly-tree-pack-winter.png', 'image/png', 198000, 1600, 900, 'Winter variants', 0, 1),
  ('90000000-0000-4000-8000-000000000003', 'e0000000-0000-4000-8000-000000000002', 'ship.png',
   'seed/media/sci-fi-cargo-ship.png', 'image/png', 512000, 1920, 1080, 'Cargo ship on a landing pad', 1, 0),
  ('90000000-0000-4000-8000-000000000004', 'e0000000-0000-4000-8000-000000000006', 'moss.jpg',
   'seed/media/mossy-stone-textures.jpg', 'image/jpeg', 350000, 2048, 2048, 'Mossy stone texture swatches', 1, 0)
ON DUPLICATE KEY UPDATE id = id;

COMMIT;
