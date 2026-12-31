import type { EquipmentHold } from './equipmentHold'
export type ArticleKind = 'device' | 'consumable'
export type EquipmentStatus = 'available' | 'reserved' | 'checked_out' | 'in_transit' | 'in_maintenance' | 'retired' | 'damaged'

export type EquipmentCondition = 'operational' | 'good' | 'fair' | 'damaged' | 'decommissioned' | 'new' | 'poor' | 'defective'

/** Gerät einer Partnerfirma, das nur in diesem Zeitraum hier ist. */
export interface EquipmentLoan { id: string; partner: string; from: string; until: string; barcode: string; rfid_tag: string; serial_number: string }

export interface Equipment {
  id: string
  tenant_id: string
  name: string
  description?: string
  sku: string
  serial_number?: string
  barcode?: string
  category_id: string
  location_id?: string
  status: EquipmentStatus
  condition: EquipmentCondition
  purchase_date?: string
  purchase_price?: number
  rental_price_day?: number
  rental_price_week?: number
  replacement_value?: number
  quantity_total?: number
  quantity_available?: number
  quantity_blocked?: number
  /** Zusätzlich zum gesperrten Bestand durch Verleihsperren entzogene Menge. */
  quantity_held?: number
  holds?: EquipmentHold[]
  /** Verbrauchsmaterial wird bei der Ausgabe verbraucht und kommt nicht zurück. */
  kind?: ArticleKind
  unit?: string
  /** 0 bedeutet: keine Warnung. */
  minimum_stock?: number
  /** Vorbereitet für den Webshop; nichts ist ohne diese Freigabe öffentlich. */
  shop_visible?: boolean
  shop_description?: string
  equipment_type_id?: string
  manufacturer?: string
  model?: string
  notes?: string
  is_active?: boolean
  weight?: number
  dimensions?: {
    length?: number
    width?: number
    height?: number
    unit?: string
  }
  image_url?: string
  image_refs?: string[]
  tags?: string[]
  custom_fields?: Record<string, unknown>
  created_at: string
  updated_at: string
  created_by_user_id?: string
  rfid_tag?: string
  loan?: EquipmentLoan
}

export interface CreateEquipmentDTO {
  name: string
  description?: string
  sku: string
  serial_number?: string
  barcode?: string
  category_id: string
  location_id?: string
  rental_price_day?: number
  rental_price_week?: number
  purchase_price?: number
  weight?: number
  dimensions?: {
    length?: number
    width?: number
    height?: number
    unit?: string
  }
  tags?: string[]
  custom_fields?: Record<string, unknown>
  rfid_tag?: string
}

export type UpdateEquipmentDTO = Partial<CreateEquipmentDTO>

export interface EquipmentListResponse {
  data: Equipment[]
  total: number
  limit: number
  offset: number
}

export interface Category {
  id: string
  tenant_id: string
  name: string
  parent_id?: string
  icon: string
  color: string
  sort_order: number
  /** Rüst- und Pufferzeit nach der Rückgabe. */
  buffer_hours?: number
  /** Zählerstände, die bei Ausgabe und Rückgabe erfasst werden. */
  reading_kinds?: string[]
  clean_after_return?: boolean
  created_at: string
  created_by_user_id?: string
}

/** View values: EUR, kg, cm. updated_at is the untouched server CAS token. */
export interface EquipmentType {
  id: string
  tenant_id: string
  name: string
  category_id?: string
  description?: string
  rental_price_day: number
  rental_price_week: number
  replacement_value: number
  manufacturer?: string
  model?: string
  sku_prefix?: string
  tags?: string[]
  weight?: number
  dimensions?: Equipment['dimensions']
  custom_fields?: Record<string, unknown>
  specifications?: Record<string, unknown>
  image_url?: string
  status_summary?: Record<string, number>
  item_count?: number
  created_at: string
  updated_at: string
}

export type DecimalInput = number | string
export interface EquipmentMetadataInput {
  name?: string
  kind?: ArticleKind
  unit?: string
  minimum_stock?: number
  shop_visible?: boolean
  shop_description?: string | null
  category_id?: string | null
  equipment_type_id?: string | null
  description?: string | null
  sku?: string | null
  barcode?: string
  serial_number?: string | null
  rental_price_day?: DecimalInput
  rental_price_week?: DecimalInput
  replacement_value?: DecimalInput
  purchase_price?: DecimalInput
  purchase_date?: string | null
  manufacturer?: string | null
  model?: string | null
  image_url?: string | null
  notes?: string | null
  custom_fields?: Record<string, unknown> | null
  weight?: DecimalInput | null
  dimensions?: { length?: DecimalInput | null; width?: DecimalInput | null; height?: DecimalInput | null; unit?: 'cm' } | null
}
export interface EquipmentInput extends EquipmentMetadataInput { name: string; quantity_total: number }
export interface EquipmentTypeMetadataInput {
  name?: string
  category_id?: string | null
  description?: string | null
  rental_price_day?: DecimalInput
  rental_price_week?: DecimalInput
  replacement_value?: DecimalInput
  manufacturer?: string | null
  model?: string | null
  sku_prefix?: string | null
  tags?: string[] | null
  weight?: DecimalInput | null
  dimensions?: EquipmentMetadataInput['dimensions']
  custom_fields?: Record<string, unknown> | null
}
export interface EquipmentTypeInput extends EquipmentTypeMetadataInput { name: string }
export interface ItemBatchInput { count: number; name_prefix?: string; start_number?: number }
