package storage

// Stats reports physical records (including tombstones) and logical live keys.
// BeforeBytes and AfterBytes cover only the last successful Compact in this session.
type Stats struct {
	ActiveKeys      int
	TotalRecords    int64
	ObsoleteRecords int64
	FileSize        int64
	BeforeBytes     int64
	AfterBytes      int64
}

func (db *DB) Stats() (Stats, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.writeErr != nil {
		return Stats{}, db.writeErr
	}
	if db.file == nil {
		return Stats{ActiveKeys: db.count()}, nil
	}
	info, err := db.file.Stat()
	if err != nil {
		return Stats{}, err
	}
	return Stats{
		ActiveKeys:      db.count(),
		TotalRecords:    db.total,
		ObsoleteRecords: db.total - int64(db.count()),
		FileSize:        info.Size(),
		BeforeBytes:     db.before,
		AfterBytes:      db.after,
	}, nil
}
