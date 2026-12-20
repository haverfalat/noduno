package api

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(dsn string) (*gorm.DB, error) {
	return gorm.Open(postgres.Open(dsn), &gorm.Config{TranslateError: true, Logger: logger.Discard})
}

func changed(result *gorm.DB, missing error) error {
	if result.Error == nil && result.RowsAffected == 0 {
		return missing
	}
	return result.Error
}
