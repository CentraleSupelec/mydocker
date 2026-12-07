package fr.centralesupelec.thuv.model;

import static java.lang.Integer.MAX_VALUE;

import fr.centralesupelec.thuv.permissions.models.CoursePermission;
import lombok.Data;
import lombok.EqualsAndHashCode;
import lombok.ToString;
import org.hibernate.annotations.CreationTimestamp;
import org.hibernate.annotations.UpdateTimestamp;
import jakarta.persistence.*;
import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.NotNull;

import java.time.LocalDateTime;
import java.util.HashSet;
import java.util.Set;
import java.util.UUID;
import java.util.stream.Collectors;

@Entity
@Table(name = "courses")
@Data
public class Course {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private Long id;
    
    @Column(nullable = false, unique = true, updatable = false)
    private UUID uuid = UUID.randomUUID();

    @NotBlank
    private String title;

    @NotBlank
    private String description;

    @NotBlank
    private String link;

    @NotBlank
    private String dockerImage;
    private Long nanoCpusLimit;
    private Long memoryBytesLimit;
    @NotNull
    private String command;

    @Column(columnDefinition = "INT4 DEFAULT 0", nullable = false)
    private int shutdownAfterMinutes;
    @Column(columnDefinition = "INT4 DEFAULT 0", nullable = false)
    private int warnShutdownMinutes;

    @NotNull
    @ManyToOne(fetch = FetchType.EAGER)
    @JoinColumn(name = "compute_type_id", nullable = false)
    @EqualsAndHashCode.Exclude
    private ComputeType computeType;

    @Enumerated(EnumType.STRING)
    @Column(nullable = false)
    private CourseStatus status;

    @NotNull
    @Column(nullable = false, columnDefinition = "BOOLEAN DEFAULT FALSE")
    private boolean saveStudentWork = false;
    private Integer workdirSize;
    private String workdirPath;

    @NotNull
    @Column(nullable = false, columnDefinition = "BOOLEAN DEFAULT FALSE")
    private boolean allowStudentToSubmit = false;

    // Labs of this course get no route to the internet: internal overlay only, no published port.
    @NotNull
    @Column(nullable = false, columnDefinition = "BOOLEAN DEFAULT FALSE")
    private boolean noInternet = false;

    @NotNull
    @Column(nullable = false, columnDefinition = "BOOLEAN DEFAULT FALSE")
    private Boolean useStudentVolume = false;
    private String studentVolumePath;

    @UpdateTimestamp
    private LocalDateTime updatedOn;
    @CreationTimestamp
    private LocalDateTime createdOn;

    @OneToMany(mappedBy = "course")
    @EqualsAndHashCode.Exclude
    private Set<UserCourse> userCourses = new HashSet<>();

    public Set<User> getStudents() {
        return this.userCourses
                .stream()
                .map(UserCourse::getUser)
                .collect(Collectors.toSet())
                ;
    }

    @ManyToOne(fetch = FetchType.EAGER)
    @JoinColumn(name = "user_id", nullable = false)
    private User creator;

    @OneToMany(orphanRemoval = true, cascade = CascadeType.ALL, mappedBy = "course")
    @EqualsAndHashCode.Exclude
    private Set<Port> ports = new HashSet<>();

    public Course setPorts(Set<Port> ports) {
        this.ports.clear();
        this.ports.addAll(
                ports.stream()
                    .peek(port -> port.setCourse(this))
                    .collect(Collectors.toSet())
        );
        return this;
    }

    @OneToMany(orphanRemoval = true, cascade = CascadeType.ALL, mappedBy = "course")
    private Set<CourseSession> sessions = new HashSet<>();

    public Course setSessions(Set<CourseSession> courseSessions) {
        this.sessions.clear();
        this.sessions.addAll(
                courseSessions.stream()
                    .peek(courseSession -> courseSession.setCourse(this))
                    .collect(Collectors.toSet())
        );
        return this;
    }

    @Column(length = MAX_VALUE)
    private String displayOptions;

    @OneToMany(fetch = FetchType.LAZY, mappedBy = "course")
    @EqualsAndHashCode.Exclude
    private Set<CoursePermission> permissions;

    @NotNull
    @Column(nullable = false, columnDefinition = "BOOLEAN DEFAULT FALSE")
    private Boolean visible = false;

    @Column(nullable = false, columnDefinition = "BOOLEAN DEFAULT FALSE")
    private boolean externalAccess = false;

    private LocalDateTime externalAccessExpirationDate;
    
    private String uid;
    private String runUid;
    @Column(nullable = false)
    private Long numberOfUsers = 0L;

    // LAZY so that loading a course never decrypts the cluster secret: an
    // undecryptable secret (e.g. key mismatch) must only break Slurm launches,
    // not every query touching courses (permissions, listings, ...).
    @ManyToOne(fetch = FetchType.LAZY)
    @JoinColumn(name = "slurm_cluster_id", nullable = true)
    @EqualsAndHashCode.Exclude
    @ToString.Exclude
    private SlurmCluster slurmCluster;

    /**
     * The one condition for magic-link guests, checked when a link is issued, when it is consumed and
     * at every session renewal. A deleted course is closed to external access whatever its external
     * access settings say.
     */
    public boolean isExternalAccessClosed() {
        return status == CourseStatus.DELETED
                || !externalAccess
                || externalAccessExpirationDate.isBefore(LocalDateTime.now());
    }
}
