ALTER TABLE case_materials
  DROP CONSTRAINT IF EXISTS case_materials_material_id_key;

ALTER TABLE case_materials
  ADD CONSTRAINT case_materials_case_id_material_id_key UNIQUE (case_id, material_id);
