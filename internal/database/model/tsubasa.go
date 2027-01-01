package model

// TsubasaConfig holds the single-instance tsubasa-tun server settings.
type TsubasaConfig struct {
	Id             int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Enable         bool   `json:"enable" gorm:"default:true"`
	Listen         string `json:"listen" gorm:"default:':15300'"`
	TunAddr        string `json:"tunAddr" gorm:"default:'10.9.0.1/24'"`
	Gateway        bool   `json:"gateway" gorm:"default:true"`
	Streams        bool   `json:"streams" gorm:"default:true"`
	Fec            bool   `json:"fec" gorm:"default:true"`
	Multi          bool   `json:"multi" gorm:"default:true"`
	Transport      string `json:"transport" gorm:"default:'udp'"`
	Look           string `json:"look" gorm:"default:''"`
	LookSite       string `json:"lookSite" gorm:"default:''"`
	ObfsPrefix     string `json:"obfsPrefix" gorm:"default:''"`
	MaxRate        string `json:"maxRate" gorm:"default:''"`
	ConnWindow     string `json:"connWindow" gorm:"default:'32M'"`
	Idle           string `json:"idle" gorm:"default:'5m'"`
	ClientToClient bool   `json:"clientToClient" gorm:"default:false"`
	Firewall       bool   `json:"firewall" gorm:"default:true"`
	PublicHost     string `json:"publicHost" gorm:"default:''"`
	ExtraToml      string `json:"extraToml" gorm:"type:text;default:''"`
}

// TsubasaUser represents one peer entry in peers.toml with traffic and expiry controls.
type TsubasaUser struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Name       string `json:"name" gorm:"uniqueIndex;not null"`
	Password   string `json:"password" gorm:"not null"`
	IPs        string `json:"ips" gorm:"not null"`
	Remark     string `json:"remark" gorm:"default:''"`
	Enable     bool   `json:"enable" gorm:"default:true"`
	Up         int64  `json:"up" gorm:"default:0"`
	Down       int64  `json:"down" gorm:"default:0"`
	Total      int64  `json:"total" gorm:"default:0"`
	ExpiryTime int64  `json:"expiryTime" gorm:"default:0"`
	CreatedAt  int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt  int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}
