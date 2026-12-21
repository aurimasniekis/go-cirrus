-- Warning areas were once also bound as one row per NUTS2, NUTS3 or FIPS
-- alias ("TYPE:code"). The aliases are now found from the area's EMMA_ID
-- when warnings are matched, so these rows only showed up as duplicates.
DELETE FROM location_bindings WHERE kind = 'region' AND auto = 1 AND code LIKE '%:%';
